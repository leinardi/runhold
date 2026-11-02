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

package workloads_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/workloads"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/composecap"
	"github.com/leinardi/runhold/internal/composelabels"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/transport/wire"
	"github.com/leinardi/runhold/internal/workloadid"
)

// The vocabulary the projection answers in, repeated here so a rename shows up as a failing test
// rather than as a test asserting a string the code no longer produces.
const (
	typeStandalone = "standalone"
	statusFailed   = "failed"
)

type workloadJSON struct {
	ID              string   `json:"id"`
	Type            string   `json:"type"`
	Name            string   `json:"name"`
	Project         *string  `json:"project"`
	Status          string   `json:"status"`
	ReplicasDesired *int64   `json:"replicasDesired"`
	ReplicasRunning *int64   `json:"replicasRunning"`
	ImageRef        string   `json:"imageRef"`
	ImageState      string   `json:"imageState"`
	ImageDigest     *string  `json:"imageDigest"`
	RemoteDigest    *string  `json:"remoteDigest"`
	ImageRefs       []string `json:"imageRefs"`
	UpdateState     *string  `json:"updateState"`
	UpdateDecision  *string  `json:"updateDecision"`
	UpdateReason    *string  `json:"updateReason"`
	RolloutState    *string  `json:"rolloutState"`
	Group           *string  `json:"group"`
	Description     *string  `json:"description"`
	Protected       bool     `json:"protected"`
	RefreshBlocked  *string  `json:"refreshBlockedReason"`
	RefreshCommand  []string `json:"refreshCommand"`
	Release         *struct {
		Status       string `json:"status"`
		PolicySource string `json:"policySource"`
	} `json:"release"`
	Flags     []string `json:"flags"`
	Nodes     []string `json:"nodes"`
	Stale     bool     `json:"stale"`
	Health    *string  `json:"health"`
	CreatedAt *string  `json:"createdAt"`
}

type listJSON struct {
	Items    []workloadJSON `json:"items"`
	Total    int            `json:"total"`
	Projects []string       `json:"projects"`
	Groups   []string       `json:"groups"`
	Counts   struct {
		All               int `json:"all"`
		NeedsAttention    int `json:"needsAttention"`
		UpdatesAvailable  int `json:"updatesAvailable"`
		ReleasesAvailable int `json:"releasesAvailable"`
	} `json:"counts"`
	Facets struct {
		Types    []facetCountJSON `json:"types"`
		Projects []facetCountJSON `json:"projects"`
		Groups   []facetCountJSON `json:"groups"`
	} `json:"facets"`
}

type facetCountJSON struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

// TestWorkloads_GroupsComposeServicesAndExcludesInstances covers what the projection is for:
// turning rows into the units an operator deploys, without double-counting.
//
// A Swarm task's container is an instance of a service already listed, and a Compose one-off is a
// command invocation with no desired state — listing either as a workload would show something
// nobody deployed and offer actions against the wrong thing.
func TestWorkloads_GroupsComposeServicesAndExcludesInstances(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")

	// Two containers of one Compose service, one standalone, one Swarm task instance, one one-off.
	seedContainer(t, queries, &containerSeed{
		id: "ctr-web-1", name: "media-web-1", project: "media", service: "web",
		image: "nginx:1", status: "running",
	})
	seedContainer(t, queries, &containerSeed{
		id: "ctr-web-2", name: "media-web-2", project: "media", service: "web",
		image: "nginx:1", status: "running",
	})
	seedContainer(t, queries, &containerSeed{
		id: "ctr-solo", name: "solo", image: "redis:7", status: "running",
	})
	seedContainer(t, queries, &containerSeed{
		id: "ctr-task", name: "svc.1.abc", image: "nginx:1", status: "running",
		swarmServiceID: "svc-1", swarmTaskID: "task-1",
	})
	seedContainer(t, queries, &containerSeed{
		id: "ctr-oneoff", name: "media-migrate-run", project: "media", service: "migrate",
		image: "migrate:1", status: "exited",
		labels: `{"` + composelabels.OneOff + `":"True"}`,
	})

	list := listWorkloads(t, queries, "")

	byName := map[string]workloadJSON{}
	for idx := range list.Items {
		byName[list.Items[idx].Name] = list.Items[idx]
	}

	if len(list.Items) != 2 {
		t.Fatalf("workloads = %d (%v), want 2: one Compose service and one standalone",
			len(list.Items), namesOf(list.Items))
	}

	web, ok := byName["web"]
	if !ok {
		t.Fatalf("the Compose service is missing: %v", namesOf(list.Items))
	}

	if web.Type != "compose" || web.Project == nil || *web.Project != "media" {
		t.Errorf("compose workload = %+v, want type compose in project media", web)
	}

	if web.ReplicasRunning == nil || *web.ReplicasRunning != 2 {
		t.Errorf("the two containers must count as two instances of one workload: %+v", web)
	}

	if _, ok := byName["solo"]; !ok {
		t.Errorf("the standalone container must be its own workload: %v", namesOf(list.Items))
	}
}

// TestWorkloads_MixedImagesBlockRefresh: backing instances can run different images after a partial
// up or a manual docker run. One imageRef cannot describe that, and picking one would be a
// confident answer to a question with no answer — so the group reports `mixed`, lists what is
// actually running, and refuses the refresh that would have no defined target.
func TestWorkloads_MixedImagesBlockRefresh(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")

	seedContainer(t, queries, &containerSeed{
		id: "ctr-a", name: "shop-api-1", project: "shop", service: "api",
		image: "api:previous", status: "running",
	})
	seedContainer(t, queries, &containerSeed{
		id: "ctr-b", name: "shop-api-2", project: "shop", service: "api",
		image: "api:1.1", status: "running",
	})

	list := listWorkloads(t, queries, "")

	if len(list.Items) != 1 {
		t.Fatalf("workloads = %d, want 1", len(list.Items))
	}

	item := list.Items[0]

	if item.ImageState != "mixed" {
		t.Fatalf("imageState = %q, want mixed", item.ImageState)
	}

	if item.ImageRef != "" {
		t.Errorf("imageRef = %q, want empty: there is no single current image", item.ImageRef)
	}

	if len(item.ImageRefs) != 2 {
		t.Errorf("imageRefs = %v, want both references", item.ImageRefs)
	}

	if item.RefreshBlocked == nil || !strings.Contains(*item.RefreshBlocked, "different images") {
		t.Errorf("refreshBlockedReason = %v, want the mixed-image explanation", item.RefreshBlocked)
	}

	if !containsString(item.Flags, "image-digest-drift") {
		t.Errorf("flags = %v, want image-digest-drift: the instances disagree", item.Flags)
	}
}

// TestWorkloads_StoppedComposeProjectIsStoppedNotFailed: a project an operator stopped is not a
// problem to be surfaced. Calling it failed would park it in the needs-attention chip until someone
// started it again. compose stop ends a container with SIGTERM, exit 143.
func TestWorkloads_StoppedComposeProjectIsStoppedNotFailed(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")

	seedContainer(t, queries, &containerSeed{
		id: "ctr-stopped", name: "media-web", project: "media", service: "web",
		image: "nginx:1", status: "exited", exitCode: new(int64(143)),
	})

	list := listWorkloads(t, queries, "")

	if list.Items[0].Status != "stopped" {
		t.Errorf("status = %q, want stopped", list.Items[0].Status)
	}

	if list.Counts.NeedsAttention != 0 {
		t.Errorf("needsAttention = %d, want 0: a stopped project is not a failure",
			list.Counts.NeedsAttention)
	}
}

// TestWorkloads_ChipCountsCoverTheWholeFilteredSet: the tallies sit next to the list and have to be
// true of everything that matches, not of the page that happened to be returned.
func TestWorkloads_ChipCountsCoverTheWholeFilteredSet(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")

	for _, spec := range []struct {
		id, name, status string
	}{
		{"ctr-1", "alpha", "running"},
		{"ctr-2", "beta", "dead"},
		{"ctr-3", "gamma", "dead"},
	} {
		seedContainer(t, queries, &containerSeed{
			id: spec.id, name: spec.name, image: "nginx:1", status: spec.status,
		})
	}

	list := listWorkloads(t, queries, "?limit=1")

	if len(list.Items) != 1 {
		t.Fatalf("items = %d, want the one-item page", len(list.Items))
	}

	if list.Total != 3 {
		t.Errorf("total = %d, want 3 — the whole matching set, not the page", list.Total)
	}

	if list.Counts.All != 3 || list.Counts.NeedsAttention != 2 {
		t.Errorf("counts = %+v, want all 3 / needsAttention 2", list.Counts)
	}
}

// TestWorkloads_SearchAndFiltersNarrowTheSet covers the server-side filtering the list depends on:
// the client cannot filter what pagination never sent it.
func TestWorkloads_SearchAndFiltersNarrowTheSet(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")

	seedContainer(t, queries, &containerSeed{
		id: "ctr-web", name: "media-web", project: "media", service: "web",
		image: "nginx:1", status: "running",
	})
	seedContainer(t, queries, &containerSeed{
		id: "ctr-db", name: "shop-db", project: "shop", service: "db",
		image: "postgres:16", status: "running",
	})
	seedContainer(t, queries, &containerSeed{
		id: "ctr-solo", name: "solo", image: "redis:7", status: "running",
	})

	cases := []struct {
		name  string
		query string
		want  []string
	}{
		{"by type", "?type=standalone", []string{"solo"}},
		{"by project", "?project=media", []string{"web"}},
		{"by name substring", "?search=db", []string{"db"}},
		{"by image", "?search=postgres", []string{"db"}},
		// The project is on the card beside the name, so searching it finds the workload.
		{"by project in search", "?search=shop", []string{"db"}},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			got := namesOf(listWorkloads(t, queries, testCase.query).Items)

			if strings.Join(got, ",") != strings.Join(testCase.want, ",") {
				t.Errorf("names = %v, want %v", got, testCase.want)
			}
		})
	}
}

// TestWorkloads_GetReturnsOneAndMissesHonestly: a workload id that no longer resolves is a 404, not
// an empty object a client would render as a real workload.
func TestWorkloads_GetReturnsOneAndMissesHonestly(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")
	seedContainer(t, queries, &containerSeed{
		id: "ctr-solo", name: "solo", image: "redis:7", status: "running",
	})

	// The id is the encoded identity the list hands out, not the raw container ID: a standalone
	// container is (node, container), and the node is part of what the detail request must name.
	standaloneID := listWorkloads(t, queries, "").Items[0].ID

	found := getWorkload(t, queries, standaloneID)
	apitest.RequireStatus(t, found, http.StatusOK)

	missing := getWorkload(t, queries, "no-such-workload")
	if missing.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", missing.Code)
	}
}

// TestWorkloads_OfflineAgentMarksStale: actions are unavailable when the agent that would run them
// is gone, and the projection says so rather than letting the UI offer a button that cannot work.
func TestWorkloads_OfflineAgentMarksStale(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "offline")
	seedContainer(t, queries, &containerSeed{
		id: "ctr-solo", name: "solo", image: "redis:7", status: "running",
	})

	item := listWorkloads(t, queries, "").Items[0]

	if !item.Stale {
		t.Error("a workload whose agent is offline must be stale")
	}

	if !containsString(item.Flags, "agent-offline") {
		t.Errorf("flags = %v, want agent-offline", item.Flags)
	}

	if item.RefreshBlocked == nil {
		t.Error("refresh must be blocked while the agent is offline")
	}
}

// TestWorkloads_SwarmServiceIgnoresRetainedTerminalTasks is the case the Swarm branch gets wrong
// most easily.
//
// Swarm keeps shutdown and replaced tasks in the same table until they age out, so a service that
// finished a rollout still has its previous image sitting there, and a task that failed days ago
// still says "failed". Deriving from all of them reports a healthy 2/2 service as failed, running a
// mixed set of images, with its digest refresh blocked — for a service that is perfectly fine.
func TestWorkloads_SwarmServiceIgnoresRetainedTerminalTasks(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")
	apitest.SeedNode(t, queries, &db.UpsertNodeParams{NodeID: "node-1", Hostname: "agent-1-host"})

	seedService(t, queries, &serviceSeed{
		id: "svc-1", name: "api", mode: "replicated", image: "api:stable",
		desired: 2, running: 2,
	})

	// Two live tasks on the current image.
	seedTask(t, queries, &taskSeed{
		id: "task-live-1", serviceID: "svc-1", nodeID: "node-1", image: "api:stable",
		current: "running", desired: "running",
	})
	seedTask(t, queries, &taskSeed{
		id: "task-live-2", serviceID: "svc-1", nodeID: "node-1", image: "api:stable",
		current: "running", desired: "running",
	})

	// Retained history: the previous image, and an old failure. Both are shut down.
	seedTask(t, queries, &taskSeed{
		id: "task-old", serviceID: "svc-1", nodeID: "node-1", image: "api:previous",
		current: "shutdown", desired: "shutdown",
	})
	seedTask(t, queries, &taskSeed{
		id: "task-failed", serviceID: "svc-1", nodeID: "node-1", image: "api:previous",
		current: "failed", desired: "shutdown",
	})

	item := listWorkloads(t, queries, "").Items[0]

	if item.Status != "running" {
		t.Errorf("status = %q, want running: the failed task is retained history", item.Status)
	}

	if item.ImageState != "uniform" || item.ImageRef != "api:stable" {
		t.Errorf("image = %q/%q, want the one image the live tasks run",
			item.ImageState, item.ImageRef)
	}

	if item.RefreshBlocked != nil {
		t.Errorf("refreshBlockedReason = %q, want none for a healthy uniform service",
			*item.RefreshBlocked)
	}

	if containsString(item.Flags, "image-digest-drift") {
		t.Errorf("flags = %v, want no drift flag", item.Flags)
	}
}

// TestWorkloads_SwarmStaleFollowsTheExecutingNodesAgent: a task's own agent_id names the agent that
// reported the snapshot — a manager — not the agent on the node running it. Reading it directly
// would call a workload reachable while the machine executing it has no agent connected, and the UI
// would offer actions that cannot run.
func TestWorkloads_SwarmStaleFollowsTheExecutingNodesAgent(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online") // the reporting manager
	seedNamedAgent(t, queries, "agent-worker", "worker-host", "offline")
	apitest.SeedNode(
		t,
		queries,
		&db.UpsertNodeParams{NodeID: "node-worker", Hostname: "worker-host"},
	)

	seedService(t, queries, &serviceSeed{
		id: "svc-1", name: "api", mode: "replicated", image: "api:1", desired: 1, running: 1,
	})
	seedTask(t, queries, &taskSeed{
		id: "task-1", serviceID: "svc-1", nodeID: "node-worker", image: "api:1",
		current: "running", desired: "running",
	})

	item := listWorkloads(t, queries, "").Items[0]

	if !item.Stale {
		t.Error("the executing node's agent is offline, so the workload is stale")
	}

	if !containsString(item.Flags, "agent-offline") {
		t.Errorf("flags = %v, want agent-offline", item.Flags)
	}
}

// TestWorkloads_GlobalServiceIsNotStopped: a global service's desired count is the daemon's, one
// task per eligible node, so it is read like a replicated one's — a node short reads pending. A row
// an older agent reported carries no desired count at all, and what runs on it is still running
// rather than "scaled to zero".
func TestWorkloads_GlobalServiceIsNotStopped(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name             string
		desired, running int64
		want             string
	}{
		{"every node runs it", 3, 3, "running"},
		{"a node short", 3, 2, "pending"},
		{"no desired count reported", 0, 3, "running"},
		{"no eligible node", 0, 0, "exited"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			queries := dbtest.Queries(t)
			seedAgent(t, queries, "online")

			seedService(t, queries, &serviceSeed{
				id: "svc-global", name: "node-exporter", mode: "global", image: "exporter:1",
				desired: tc.desired,
			})

			// The running count is the live tasks', one per node.
			for idx := range tc.running {
				nodeID := fmt.Sprintf("node-%d", idx+1)
				apitest.SeedNode(
					t,
					queries,
					&db.UpsertNodeParams{NodeID: nodeID, Hostname: nodeID + "-host"},
				)
				seedTask(t, queries, &taskSeed{
					id:        "task-" + nodeID,
					serviceID: "svc-global",
					nodeID:    nodeID,
					image:     "exporter:1",
					current:   "running",
					desired:   "running",
				})
			}

			item := listWorkloads(t, queries, "").Items[0]

			if item.Status != tc.want {
				t.Errorf("status = %q, want %q", item.Status, tc.want)
			}
		})
	}
}

// TestWorkloads_ReplicatedScaledToZeroIsScaledDown: a replicated service an operator scaled to zero
// has no task that exited, so it reads scaled-down rather than exited, and never needs attention
// (QA-132). A global service with no eligible node is the other zero, and keeps exited (above).
func TestWorkloads_ReplicatedScaledToZeroIsScaledDown(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")
	seedService(t, queries, &serviceSeed{
		id: "svc-zero", name: "scaled-zero", mode: "replicated", image: "nginx:1", desired: 0,
	})

	list := listWorkloads(t, queries, "")
	item := list.Items[0]

	if item.Status != "scaled-down" {
		t.Errorf("status = %q, want scaled-down", item.Status)
	}

	if list.Counts.NeedsAttention != 0 {
		t.Errorf(
			"needsAttention = %d, want 0 for a service scaled to zero",
			list.Counts.NeedsAttention,
		)
	}
}

// TestWorkloads_JobStateComesFromItsTasks: a run-to-completion job runs nothing once it is done, so
// its replica counts say "0 of 1" for a job that succeeded. Swarm schedules a job's tasks towards
// "complete", not "running", so they are its live tasks — and the job is placed on their nodes.
func TestWorkloads_JobStateComesFromItsTasks(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		mode    string
		current []string
		want    string
	}{
		{"finished replicated job", "replicated-job", []string{"complete", "complete"}, "complete"},
		{"finished global job", "global-job", []string{"complete"}, "complete"},
		{"job still running", "replicated-job", []string{"complete", "running"}, "running"},
		{"job starting", "replicated-job", []string{"complete", "starting"}, "pending"},
		{"job with a failed task", "replicated-job", []string{"complete", "failed"}, statusFailed},
		{"job whose tasks aged out", "replicated-job", nil, "exited"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			queries := dbtest.Queries(t)
			seedAgent(t, queries, "online")
			apitest.SeedNode(t, queries, &db.UpsertNodeParams{NodeID: "node-1", Hostname: "castor"})

			seedService(t, queries, &serviceSeed{
				id: "svc-job", name: "backup-runner", mode: tc.mode, image: "backup:2", desired: 2,
			})

			for idx, current := range tc.current {
				seedTask(t, queries, &taskSeed{
					id: fmt.Sprintf("task-%d", idx), serviceID: "svc-job", nodeID: "node-1",
					image: "backup:2", current: current, desired: "complete",
				})
			}

			list := listWorkloads(t, queries, "")
			item := list.Items[0]

			if item.Status != tc.want {
				t.Errorf("status = %q, want %q (%+v)", item.Status, tc.want, item)
			}

			if len(tc.current) > 0 && strings.Join(item.Nodes, ",") != "castor" {
				t.Errorf("nodes = %v, want the node its tasks ran on", item.Nodes)
			}

			if tc.want == "complete" && list.Counts.NeedsAttention != 0 {
				t.Errorf(
					"needsAttention = %d, want 0: a finished job needs nothing",
					list.Counts.NeedsAttention,
				)
			}
		})
	}
}

// TestWorkloads_PendingServiceIsNotFailed: a replicated service whose tasks are all still on their
// way to running — waiting for a node, a pull, a start — is pending. It reads failed when a task
// failed inside the crash-loop window the problems feed uses, and when it has no task at all.
func TestWorkloads_PendingServiceIsNotFailed(t *testing.T) {
	t.Parallel()

	now := time.Now().UTC()

	cases := []struct {
		name     string
		live     []string
		failedAt time.Time
		want     string
	}{
		{name: "waiting for a node", live: []string{"pending"}, want: "pending"},
		{name: "preparing and starting", live: []string{"preparing", "starting"}, want: "pending"},
		{
			name: "a failure inside the window", live: []string{"pending"},
			failedAt: now.Add(-5 * time.Minute), want: statusFailed,
		},
		{
			name: "a failure long before the window", live: []string{"pending"},
			failedAt: now.Add(-2 * time.Hour), want: "pending",
		},
		{name: "no task at all", want: statusFailed},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			queries := dbtest.Queries(t)
			seedAgent(t, queries, "online")
			apitest.SeedNode(t, queries, &db.UpsertNodeParams{NodeID: "node-1", Hostname: "castor"})

			seedService(t, queries, &serviceSeed{
				id: "svc-1", name: "api", mode: "replicated", image: "api:1",
				desired: int64(max(len(tc.live), 1)),
			})

			for idx, current := range tc.live {
				seedTask(t, queries, &taskSeed{
					id: fmt.Sprintf("task-%d", idx), serviceID: "svc-1", nodeID: "node-1",
					image: "api:1", current: current, desired: "running",
				})
			}

			if !tc.failedAt.IsZero() {
				seedTask(t, queries, &taskSeed{
					id: "task-failed", serviceID: "svc-1", nodeID: "node-1", image: "api:1",
					current: "rejected", desired: "shutdown", finishedAt: tc.failedAt,
				})
			}

			if got := listWorkloads(t, queries, "").Items[0].Status; got != tc.want {
				t.Errorf("status = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestWorkloads_JobOutcomeIsTerminal: a job is read from its newest attempt per slot, or per node
// for a global job, whatever that attempt's desired state — Swarm moves a failed job task to desired
// shutdown, where the live set never sees it. A failed attempt is the job's outcome however long
// ago it finished, and a newer attempt that succeeded replaces it.
func TestWorkloads_JobOutcomeIsTerminal(t *testing.T) {
	t.Parallel()

	now := time.Now().UTC()
	slot := int64(1)

	// A one-completion job runs every attempt in slot 0, which inventory stores as NULL: these
	// attempts carry no slot at all, the way the real ingest path delivers them.

	cases := []struct {
		name  string
		mode  string
		tasks []taskSeed
		want  string
	}{
		{
			name: "a global job that failed hours ago", mode: "global-job",
			tasks: []taskSeed{{
				id: "task-1", current: "failed", desired: "shutdown",
				createdAt: now.Add(-3 * time.Hour), finishedAt: now.Add(-2 * time.Hour),
			}},
			want: statusFailed,
		},
		{
			name: "a replicated job whose every attempt failed long ago", mode: "replicated-job",
			tasks: []taskSeed{
				{
					id: "task-1", slot: &slot, current: "failed", desired: "shutdown",
					createdAt: now.Add(-50 * time.Hour), finishedAt: now.Add(-50 * time.Hour),
				},
				{
					id: "task-2", slot: &slot, current: "failed", desired: "shutdown",
					createdAt: now.Add(-49 * time.Hour), finishedAt: now.Add(-49 * time.Hour),
				},
			},
			want: statusFailed,
		},
		{
			name: "a failed attempt then a newer successful one", mode: "replicated-job",
			tasks: []taskSeed{
				{
					id: "task-1", current: "failed", desired: "shutdown",
					createdAt: now.Add(-10 * time.Minute), finishedAt: now.Add(-9 * time.Minute),
				},
				{
					id: "task-2", current: "complete", desired: "complete",
					createdAt: now.Add(-8 * time.Minute), finishedAt: now.Add(-7 * time.Minute),
				},
			},
			want: "complete",
		},
		{
			name: "a retried slot completes while another slot's newest attempt failed",
			mode: "replicated-job",
			tasks: []taskSeed{
				{
					id: "task-1", current: "failed", desired: "shutdown",
					createdAt: now.Add(-10 * time.Minute), finishedAt: now.Add(-9 * time.Minute),
				},
				{
					id: "task-2", current: "complete", desired: "complete",
					createdAt: now.Add(-8 * time.Minute), finishedAt: now.Add(-7 * time.Minute),
				},
				{
					id: "task-3", slot: &slot, current: "failed", desired: "shutdown",
					createdAt: now.Add(-6 * time.Minute), finishedAt: now.Add(-5 * time.Minute),
				},
			},
			want: statusFailed,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			queries := dbtest.Queries(t)
			seedAgent(t, queries, "online")
			apitest.SeedNode(t, queries, &db.UpsertNodeParams{NodeID: "node-1", Hostname: "castor"})

			seedService(t, queries, &serviceSeed{
				id: "svc-job", name: "backup-runner", mode: tc.mode, image: "backup:2", desired: 1,
			})

			for idx := range tc.tasks {
				task := tc.tasks[idx]
				task.serviceID, task.nodeID, task.image = "svc-job", "node-1", "backup:2"
				seedTask(t, queries, &task)
			}

			if got := listWorkloads(t, queries, "").Items[0].Status; got != tc.want {
				t.Errorf("status = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestWorkloads_NodeFilterMatchesEveryKindOnTheNode: the node detail lists what runs on one node,
// whatever kind of workload it is, and matches the node by ID — two nodes can share a hostname.
func TestWorkloads_NodeFilterMatchesEveryKindOnTheNode(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")
	apitest.SeedNode(t, queries, &db.UpsertNodeParams{NodeID: "node-1", Hostname: "twin"})
	apitest.SeedNode(t, queries, &db.UpsertNodeParams{NodeID: "node-2", Hostname: "twin"})

	seedService(t, queries, &serviceSeed{
		id: "svc-1", name: "api", mode: "replicated", image: "api:1", desired: 2, running: 2,
	})
	seedTask(t, queries, &taskSeed{
		id: "task-1", serviceID: "svc-1", nodeID: "node-1", image: "api:1",
		current: "running", desired: "running",
	})
	seedTask(t, queries, &taskSeed{
		id: "task-2", serviceID: "svc-1", nodeID: "node-2", image: "api:1",
		current: "running", desired: "running",
	})
	seedService(t, queries, &serviceSeed{
		id: "svc-2", name: "worker", mode: "replicated", image: "worker:1", desired: 1, running: 1,
	})
	seedTask(t, queries, &taskSeed{
		id: "task-3", serviceID: "svc-2", nodeID: "node-2", image: "worker:1",
		current: "running", desired: "running",
	})
	seedContainer(t, queries, &containerSeed{
		id: "ctr-web", name: "media-web-1", project: "media", service: "web",
		image: "nginx:1", status: "running", nodeID: "node-1",
	})
	seedContainer(t, queries, &containerSeed{
		id: "ctr-solo", name: "solo", image: "redis:7", status: "running", nodeID: "node-1",
	})
	seedContainer(t, queries, &containerSeed{
		id: "ctr-other", name: "other", image: "redis:7", status: "running", nodeID: "node-2",
	})

	list := listWorkloads(t, queries, "?node=node-1&sort=name")

	if got := strings.Join(namesOf(list.Items), ","); got != "api,solo,web" || list.Total != 3 {
		t.Errorf("node-1 workloads = %q (total %d), want api,solo,web (3)", got, list.Total)
	}

	if list.Counts.All != 3 {
		t.Errorf("counts.all = %d, want 3: the chips count the node's workloads", list.Counts.All)
	}
}

// TestWorkloads_ComposeDetailIsAddressable: an id containing path separators is an id no detail
// request can reach — chi matches {id} against one segment, and a percent-encoded slash is decoded
// before routing. The list would show workloads whose detail page always 404s.
func TestWorkloads_ComposeDetailIsAddressable(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")
	seedContainer(t, queries, &containerSeed{
		id: "ctr-web", name: "media-web", project: "media", service: "web",
		image: "nginx:1", status: "running",
	})

	item := listWorkloads(t, queries, "").Items[0]

	if strings.ContainsAny(item.ID, "/?#") {
		t.Fatalf("id = %q, want something addressable in a URL path segment", item.ID)
	}

	rec := getWorkload(t, queries, item.ID)
	if rec.Code != http.StatusOK {
		t.Errorf("detail status = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
}

// TestWorkloads_InstanceStatesAreDistinguished: containers.status is Docker's own state, and the
// non-running ones mean different things an operator would act on differently. A crash-looping
// container reported as "exited" says the opposite of what is happening — it is not stopped, it is
// failing over and over.
func TestWorkloads_InstanceStatesAreDistinguished(t *testing.T) {
	t.Parallel()

	// An instance is "state" or "state/exit", with "oom" appended for an OOM kill: an exited
	// container's reading depends on how it ended, as on the containers list.
	cases := []struct {
		name     string
		statuses []string
		want     string
	}{
		{"all running", []string{"running", "running"}, "running"},
		{"one crash-looping", []string{"running", "restarting"}, "restarting"},
		{"all paused", []string{"paused", "paused"}, "paused"},
		{"created but not started", []string{"created"}, "pending"},
		{"partially up", []string{"running", "exited/0"}, "pending"},
		{"deliberately stopped", []string{"exited/137", "exited/143"}, "stopped"},
		{"stopped and finished", []string{"exited/137", "exited/0"}, "exited"},
		{"all finished", []string{"exited/0", "exited/0"}, "exited"},
		{"one dead", []string{"running", "dead"}, "failed"},
		{"an error exit", []string{"running", "exited/3"}, "failed"},
		{"an OOM kill, though 137", []string{"exited/137/oom"}, "failed"},
		{"an exit nobody reported", []string{"exited"}, "failed"},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			queries := dbtest.Queries(t)
			seedAgent(t, queries, "online")

			for idx, instance := range testCase.statuses {
				seed := &containerSeed{
					id:      fmt.Sprintf("ctr-%d", idx),
					name:    fmt.Sprintf("media-web-%d", idx),
					project: "media",
					service: "web",
					image:   "nginx:1",
				}
				applyInstance(t, seed, instance)
				seedContainer(t, queries, seed)
			}

			got := listWorkloads(t, queries, "").Items[0].Status

			if got != testCase.want {
				t.Errorf("status = %q, want %q for instances %v",
					got, testCase.want, testCase.statuses)
			}
		})
	}
}

// TestWorkloads_StartFailedContainerIsFailed: a created container whose start failed is a failure,
// not a container waiting to be started. Docker leaves it in "created" either way, and only its
// error or its exit code tells the two apart; neither one known says nothing, so it stays pending.
func TestWorkloads_StartFailedContainerIsFailed(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		exitCode   *int64
		startError string
		want       string
	}{
		{"start error", nil, `exec: "nope": executable file not found`, "failed"},
		{"non-zero exit code", new(int64(127)), "", "failed"},
		{"exit code 0 and no error", new(int64(0)), "", "pending"},
		{"nothing reported", nil, "", "pending"},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			queries := dbtest.Queries(t)
			seedAgent(t, queries, "online")

			seedContainer(t, queries, &containerSeed{
				id: "ctr-created", name: "start-failed", image: "busybox:1", status: "created",
				exitCode: testCase.exitCode, startError: testCase.startError,
			})

			got := listWorkloads(t, queries, "").Items[0].Status
			if got != testCase.want {
				t.Errorf("status = %q, want %q", got, testCase.want)
			}
		})
	}
}

// TestWorkloads_NeedsAttentionCountsOnlyLiveRollbacks: the rollback-detected badge is also raised
// for "rollback_completed", so counting the badge would park a service that recovered hours ago in
// the operator's attention list until Docker happened to overwrite the field.
func TestWorkloads_NeedsAttentionCountsOnlyLiveRollbacks(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")

	apitest.SeedNode(t, queries, &db.UpsertNodeParams{NodeID: "node-1", Hostname: "agent-1-host"})

	seedService(t, queries, &serviceSeed{
		id: "svc-live", name: "live", mode: "replicated", image: "api:stable",
		desired: 1, running: 1, rollout: "rollback_paused",
	})
	seedService(t, queries, &serviceSeed{
		id: "svc-done", name: "done", mode: "replicated", image: "api:stable",
		desired: 1, running: 1, rollout: "rollback_completed",
	})

	// The read replaces replicas_running with a live task count, so a service with no running task
	// is failed — which would make both of these need attention for the wrong reason.
	seedTask(t, queries, &taskSeed{
		id: "task-live", serviceID: "svc-live", nodeID: "node-1", image: "api:stable",
		current: "running", desired: "running",
	})
	seedTask(t, queries, &taskSeed{
		id: "task-done", serviceID: "svc-done", nodeID: "node-1", image: "api:stable",
		current: "running", desired: "running",
	})

	list := listWorkloads(t, queries, "")

	if list.Counts.NeedsAttention != 1 {
		t.Errorf("needsAttention = %d, want 1: only the rollback still in progress",
			list.Counts.NeedsAttention)
	}

	got := namesOf(listWorkloads(t, queries, "?chip=needsAttention").Items)
	if strings.Join(got, ",") != "live" {
		t.Errorf("chip=needsAttention = %v, want [live]", got)
	}
}

// TestWorkloads_HealthIsTheWorstLiveVerdict: a workload's health is its least healthy live
// instance's, for a Swarm service from its task containers. A stopped container's last verdict is
// history, and an unhealthy workload counts in Needs attention.
func TestWorkloads_HealthIsTheWorstLiveVerdict(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")

	apitest.SeedNode(t, queries, &db.UpsertNodeParams{NodeID: "node-1", Hostname: "agent-1-host"})

	seedService(t, queries, &serviceSeed{
		id: "svc-api", name: "api", mode: "replicated", image: "api:stable", desired: 2, running: 2,
	})

	for idx, health := range []string{"healthy", "unhealthy"} {
		taskID := fmt.Sprintf("task-%d", idx)
		seedTask(t, queries, &taskSeed{
			id: taskID, serviceID: "svc-api", nodeID: "node-1", image: "api:stable",
			current: "running", desired: "running",
		})
		seedContainer(t, queries, &containerSeed{
			id: fmt.Sprintf(
				"ctr-api-%d",
				idx,
			),
			name:           fmt.Sprintf("api.%d", idx+1),
			image:          "api:stable",
			status:         "running",
			swarmServiceID: "svc-api",
			swarmTaskID:    taskID,
			health:         health,
		})
	}

	// A Compose service whose only unhealthy container has stopped: healthy.
	seedContainer(t, queries, &containerSeed{
		id: "ctr-web-1", name: "media-web-1", project: "media", service: "web", image: "nginx:1",
		status: "running", health: "starting",
	})
	seedContainer(t, queries, &containerSeed{
		id: "ctr-web-2", name: "media-web-2", project: "media", service: "web", image: "nginx:1",
		status: "exited", exitCode: new(int64(0)), health: "unhealthy",
	})

	// A standalone container with no health check.
	seedContainer(
		t,
		queries,
		&containerSeed{id: "ctr-solo", name: "solo", image: "busybox:1", status: "running"},
	)

	list := listWorkloads(t, queries, "")

	want := map[string]string{"api": "unhealthy", "web": "starting", "solo": ""}

	for _, item := range list.Items {
		got := ""
		if item.Health != nil {
			got = *item.Health
		}

		if got != want[item.Name] {
			t.Errorf("%s: health = %q, want %q", item.Name, got, want[item.Name])
		}
	}

	if list.Counts.NeedsAttention != 1 {
		t.Errorf(
			"needsAttention = %d, want 1: only the unhealthy service",
			list.Counts.NeedsAttention,
		)
	}
}

// TestWorkloads_PausedRolloutReadsUpdatePaused: Docker pauses a rollout when its new tasks fail, so
// a paused service usually has failed tasks and no running replica. It still reads update-paused,
// not failed: it waits on an operator to resume or roll back. A paused forward update leaves Needs
// attention, and a paused rollback stays in it, as a rollback still in progress.
func TestWorkloads_PausedRolloutReadsUpdatePaused(t *testing.T) {
	t.Parallel()

	cases := []struct {
		rollout       string
		wantAttention int
	}{
		{rollout: "paused", wantAttention: 0},
		{rollout: "rollback_paused", wantAttention: 1},
	}

	for _, tc := range cases {
		t.Run(tc.rollout, func(t *testing.T) {
			t.Parallel()

			queries := dbtest.Queries(t)
			seedAgent(t, queries, "online")

			apitest.SeedNode(
				t,
				queries,
				&db.UpsertNodeParams{NodeID: "node-1", Hostname: "agent-1-host"},
			)

			seedService(t, queries, &serviceSeed{
				id: "svc-paused", name: "paused", mode: "replicated", image: "api:stable",
				desired: 1, running: 0, rollout: tc.rollout,
			})
			seedTask(t, queries, &taskSeed{
				id: "task-failed", serviceID: "svc-paused", nodeID: "node-1", image: "api:stable",
				current: "failed", desired: "running",
			})

			list := listWorkloads(t, queries, "")

			if got := list.Items[0].Status; got != "update-paused" {
				t.Errorf("status = %q, want update-paused", got)
			}

			if list.Counts.NeedsAttention != tc.wantAttention {
				t.Errorf(
					"needsAttention = %d, want %d",
					list.Counts.NeedsAttention,
					tc.wantAttention,
				)
			}
		})
	}
}

// TestWorkloads_RolloutStateIsReportedSeparately: a client gates overlapping mutations on Docker's
// rollout status, which is a different question from image freshness. Both are reported, because
// answering one with the other calls a mid-rollout service up to date, or an outdated one busy.
func TestWorkloads_RolloutStateIsReportedSeparately(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")

	apitest.SeedNode(t, queries, &db.UpsertNodeParams{NodeID: "node-1", Hostname: "agent-1-host"})

	seedService(t, queries, &serviceSeed{
		id: "svc-1", name: "api", mode: "replicated", image: "api:stable",
		desired: 1, running: 1, rollout: "updating",
	})
	seedTask(t, queries, &taskSeed{
		id: "task-1", serviceID: "svc-1", nodeID: "node-1", image: "api:stable",
		current: "running", desired: "running",
	})
	seedContainer(t, queries, &containerSeed{
		id: "ctr-solo", name: "solo", image: "redis:7", status: "running",
	})

	byName := map[string]workloadJSON{}
	for _, item := range listWorkloads(t, queries, "").Items {
		byName[item.Name] = item
	}

	api := byName["api"]
	if api.RolloutState == nil || *api.RolloutState != "updating" {
		t.Errorf("rolloutState = %v, want updating", api.RolloutState)
	}

	// An in-flight rollout is not an image-policy answer, and reporting it as one would show
	// "updating" where the update badge belongs.
	if api.UpdateState != nil {
		t.Errorf("updateState = %v, want absent: no image check has run", *api.UpdateState)
	}

	// A container has no Swarm rollout at all, and "" would read as a state Docker does not have.
	if byName["solo"].RolloutState != nil {
		t.Errorf("rolloutState = %v, want null for a standalone container",
			*byName["solo"].RolloutState)
	}
}

// TestWorkloads_ProtectLabelIsProjected: removal is refused for a protected workload, so the UI has
// to know before it offers the button. The label is runhold.prune.protect — the card used to read a
// runhold.protect that matches nothing, which reported every protected workload as unprotected.
func TestWorkloads_ProtectLabelIsProjected(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")

	apitest.SeedNode(t, queries, &db.UpsertNodeParams{NodeID: "node-1", Hostname: "agent-1-host"})

	seedService(t, queries, &serviceSeed{
		id: "svc-1", name: "api", mode: "replicated", image: "api:stable",
		desired: 1, running: 1, labels: `{"runhold.prune.protect":"true"}`,
	})
	seedTask(t, queries, &taskSeed{
		id: "task-1", serviceID: "svc-1", nodeID: "node-1", image: "api:stable",
		current: "running", desired: "running",
	})
	// Only the second instance carries the label: removing the group would take it with them, so
	// the group is protected.
	seedContainer(t, queries, &containerSeed{
		id: "ctr-web-1", name: "media-web-1", project: "media", service: "web",
		image: "nginx:1", status: "running",
	})
	seedContainer(t, queries, &containerSeed{
		id: "ctr-web-2", name: "media-web-2", project: "media", service: "web",
		image: "nginx:1", status: "running",
		labels: `{"runhold.prune.protect":"true"}`,
	})
	seedContainer(t, queries, &containerSeed{
		id: "ctr-solo", name: "solo", image: "redis:7", status: "running",
	})

	byName := map[string]workloadJSON{}
	for _, item := range listWorkloads(t, queries, "").Items {
		byName[item.Name] = item
	}

	if !byName["api"].Protected {
		t.Error("a service labeled runhold.prune.protect must be reported as protected")
	}

	if !byName["web"].Protected {
		t.Error("a Compose group with one protected instance must be reported as protected")
	}

	if byName["solo"].Protected {
		t.Error("an unlabelled container must not be reported as protected")
	}
}

// TestWorkloads_GroupAndDescriptionAreProjected: both labels are surfaced read-only, so every
// workload kind has to carry them -- a Compose service reads them off its instances exactly as a
// Swarm service reads them off its spec. Absent rather than empty when unset: a workload with no
// group is not in a group named "".
func TestWorkloads_GroupAndDescriptionAreProjected(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")
	apitest.SeedNode(t, queries, &db.UpsertNodeParams{NodeID: "node-1", Hostname: "agent-1-host"})

	seedService(t, queries, &serviceSeed{
		id: "svc-1", name: "api", mode: "replicated", image: "api:stable",
		desired: 1, running: 1,
		labels: `{"runhold.group":"edge","runhold.description":"Public API"}`,
	})
	seedTask(t, queries, &taskSeed{
		id: "task-1", serviceID: "svc-1", nodeID: "node-1", image: "api:stable",
		current: "running", desired: "running",
	})
	seedContainer(t, queries, &containerSeed{
		id: "ctr-web-1", name: "media-web-1", project: "media", service: "web",
		image: "nginx:1", status: "running",
		labels: `{"runhold.group":"edge","runhold.description":"Reverse proxy"}`,
	})
	seedContainer(t, queries, &containerSeed{
		id: "ctr-solo", name: "solo", image: "redis:7", status: "running",
	})

	byName := map[string]workloadJSON{}
	for _, item := range listWorkloads(t, queries, "").Items {
		byName[item.Name] = item
	}

	for _, want := range []struct {
		name        string
		group       string
		description string
	}{
		{name: "api", group: "edge", description: "Public API"},
		{name: "web", group: "edge", description: "Reverse proxy"},
	} {
		item := byName[want.name]

		if item.Group == nil || *item.Group != want.group {
			t.Errorf("%s group = %v, want %q", want.name, item.Group, want.group)
		}

		if item.Description == nil || *item.Description != want.description {
			t.Errorf("%s description = %v, want %q", want.name, item.Description, want.description)
		}
	}

	if byName["solo"].Group != nil || byName["solo"].Description != nil {
		t.Errorf("an unlabelled container reported group %v / description %v, want both absent",
			byName["solo"].Group, byName["solo"].Description)
	}
}

// TestWorkloads_GroupFilterAndGroupList: the filter is server-side because the list is paginated --
// a client cannot filter what pagination never sent it -- and the group list is drawn from the whole
// inventory for the same reason the project list is, so the picker still offers a group whose only
// workload is on a later page.
func TestWorkloads_GroupFilterAndGroupList(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")

	seedContainer(t, queries, &containerSeed{
		id: "ctr-a", name: "alpha", image: "redis:7", status: "running",
		labels: `{"runhold.group":"edge"}`,
	})
	seedContainer(t, queries, &containerSeed{
		id: "ctr-b", name: "bravo", image: "redis:7", status: "running",
		labels: `{"runhold.group":"core"}`,
	})
	seedContainer(t, queries, &containerSeed{
		id: "ctr-c", name: "charlie", image: "redis:7", status: "running",
	})

	all := listWorkloads(t, queries, "")
	if !slices.Equal(all.Groups, []string{"core", "edge"}) {
		t.Errorf(
			"groups = %v, want sorted [core edge] with the ungrouped workload contributing none",
			all.Groups,
		)
	}

	filtered := listWorkloads(t, queries, "?group=edge")
	if filtered.Total != 1 || len(filtered.Items) != 1 || filtered.Items[0].Name != "alpha" {
		t.Fatalf("group=edge returned %d items %v, want only alpha", filtered.Total, filtered.Items)
	}

	// Still whole under a filter: narrowing to one group must not remove the others from the picker,
	// or selecting a group would be a one-way trip.
	if !slices.Equal(filtered.Groups, []string{"core", "edge"}) {
		t.Errorf("groups under a group filter = %v, want the full list", filtered.Groups)
	}

	// The filter is exact, not a substring or a prefix: the label is opaque to Runhold.
	if partial := listWorkloads(t, queries, "?group=edg"); partial.Total != 0 {
		t.Errorf("group=edg matched %d workloads, want 0", partial.Total)
	}
}

// TestWorkloads_FacetCountsIgnoreOnlyTheirOwnFilter: each facet menu counts what the list would
// show if that value were chosen, so it honors every other active filter but not its own. Honoring
// its own would show every alternative as zero and make switching values look pointless.
func TestWorkloads_FacetCountsIgnoreOnlyTheirOwnFilter(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")

	seedContainer(t, queries, &containerSeed{
		id: "ctr-a", name: "alpha", image: "redis:7", status: "running",
		labels: `{"runhold.group":"edge"}`,
	})
	seedContainer(t, queries, &containerSeed{
		id: "ctr-b", name: "bravo", image: "redis:7", status: "running",
		labels: `{"runhold.group":"core"}`,
	})
	seedContainer(t, queries, &containerSeed{
		id: "ctr-c", name: "charlie", image: "redis:7", status: "running",
	})
	seedContainer(t, queries, &containerSeed{
		id: "ctr-w", name: "shop-web", project: "shop", service: "web",
		image: "nginx:1", status: "running", labels: `{"runhold.group":"edge"}`,
	})

	// A one-item page as well: the counts describe the matching set, not what fit on the page.
	list := listWorkloads(t, queries, "?group=edge&type=standalone&limit=1")

	wantGroups := []facetCountJSON{{Value: "core", Count: 1}, {Value: "edge", Count: 1}}
	if !slices.Equal(list.Facets.Groups, wantGroups) {
		t.Errorf(
			"group facet = %v, want %v (type applied, group not)",
			list.Facets.Groups,
			wantGroups,
		)
	}

	wantTypes := []facetCountJSON{{Value: "compose", Count: 1}, {Value: typeStandalone, Count: 1}}
	if !slices.Equal(list.Facets.Types, wantTypes) {
		t.Errorf("type facet = %v, want %v (group applied, type not)", list.Facets.Types, wantTypes)
	}

	// Both other filters apply, leaving only the standalone edge workload, which has no project.
	if len(list.Facets.Projects) != 0 {
		t.Errorf("project facet = %v, want none", list.Facets.Projects)
	}

	unfiltered := listWorkloads(t, queries, "")

	wantProjects := []facetCountJSON{{Value: "shop", Count: 1}}
	if !slices.Equal(unfiltered.Facets.Projects, wantProjects) {
		t.Errorf("unfiltered project facet = %v, want %v", unfiltered.Facets.Projects, wantProjects)
	}
}

// TestWorkloads_ProjectListIsNotLimitedToThePage: the project picker is built from this list, and a
// list drawn from the page would drop the option that filters to a project the page excludes —
// exactly the option an operator reaches for.
func TestWorkloads_ProjectListIsNotLimitedToThePage(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")

	seedContainer(t, queries, &containerSeed{
		id: "ctr-a", name: "alpha-web", project: "alpha", service: "web",
		image: "nginx:1", status: "running",
	})
	seedContainer(t, queries, &containerSeed{
		id: "ctr-z", name: "zulu-web", project: "zulu", service: "web",
		image: "nginx:1", status: "running",
	})

	list := listWorkloads(t, queries, "?limit=1")

	if len(list.Items) != 1 {
		t.Fatalf("items = %d, want the one-item page", len(list.Items))
	}

	if strings.Join(list.Projects, ",") != "alpha,zulu" {
		t.Errorf("projects = %v, want both projects sorted", list.Projects)
	}

	// Nor to the filter already applied: a picker rebuilt from the filtered set would collapse to
	// the project just chosen, leaving no way back to the other one.
	filtered := listWorkloads(t, queries, "?project=alpha")

	if strings.Join(filtered.Projects, ",") != "alpha,zulu" {
		t.Errorf("projects under ?project=alpha = %v, want both projects", filtered.Projects)
	}
}

// TestWorkloads_UpdateStateCarriesItsExplanation: the badge's tooltip is where "why can't I update
// this?" is answered. A state with no decision and no reason renders a badge that states a
// conclusion and refuses to explain it.
func TestWorkloads_UpdateStateCarriesItsExplanation(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")
	apitest.SeedNode(t, queries, &db.UpsertNodeParams{NodeID: "node-1", Hostname: "agent-1-host"})

	// Digest-pinned: there is no mutable tag to re-resolve, which is a state the projection can
	// derive without any image check having run.
	const pinned = "api@sha256:" +
		"1111111111111111111111111111111111111111111111111111111111111111"

	seedService(t, queries, &serviceSeed{
		id: "svc-1", name: "api", mode: "replicated", image: pinned, desired: 1, running: 1,
	})
	seedTask(t, queries, &taskSeed{
		id: "task-1", serviceID: "svc-1", nodeID: "node-1", image: pinned,
		current: "running", desired: "running",
	})

	item := listWorkloads(t, queries, "").Items[0]

	if item.UpdateState == nil || *item.UpdateState != "pinned" {
		t.Fatalf("updateState = %v, want pinned", item.UpdateState)
	}

	if item.UpdateDecision == nil || *item.UpdateDecision == "" {
		t.Error("a reported update state must carry the decision the badge labels it with")
	}

	if item.UpdateReason == nil || *item.UpdateReason == "" {
		t.Error("a reported update state must carry the reason the badge explains it with")
	}
}

// TestWorkloads_NodesAreHostnames: the projection joins nodes so the client does not have to. A
// bare node ID here would reach the UI as a truncated hex string where a hostname belongs.
func TestWorkloads_NodesAreHostnames(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")
	apitest.SeedNode(
		t,
		queries,
		&db.UpsertNodeParams{NodeID: "node-1", Hostname: "worker-alpha-01"},
	)

	seedService(t, queries, &serviceSeed{
		id: "svc-1", name: "api", mode: "replicated", image: "api:stable", desired: 1, running: 1,
	})
	seedTask(t, queries, &taskSeed{
		id: "task-1", serviceID: "svc-1", nodeID: "node-1", image: "api:stable",
		current: "running", desired: "running",
	})

	item := listWorkloads(t, queries, "").Items[0]

	if strings.Join(item.Nodes, ",") != "worker-alpha-01" {
		t.Errorf("nodes = %v, want the hostname", item.Nodes)
	}
}

// TestWorkloads_FailingServiceNamesTheNodeItLastRanOn: a failing service's replacement task waits
// with no node while the attempt that failed ran on one, and the detail page lists that node. The
// card falls back to the nodes of the newest placed attempts rather than reading "—", but never to
// an attempt a newer one in the same slot has replaced, never for a service a live task places, and
// never for one scaled to zero.
func TestWorkloads_FailingServiceNamesTheNodeItLastRanOn(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")
	apitest.SeedNode(t, queries, &db.UpsertNodeParams{NodeID: "node-old", Hostname: "old-host"})
	apitest.SeedNode(t, queries, &db.UpsertNodeParams{NodeID: "node-ch7", Hostname: "ch7"})

	slot := int64(1)
	base := time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC)

	seedService(t, queries, &serviceSeed{
		id: "svc-fail", name: "broken", mode: "replicated", image: "broken:1", desired: 1,
	})
	seedTask(t, queries, &taskSeed{
		id: "task-older", serviceID: "svc-fail", nodeID: "node-old", image: "broken:1",
		current: "failed", desired: "shutdown", slot: &slot, createdAt: base,
	})
	seedTask(t, queries, &taskSeed{
		id: "task-newest", serviceID: "svc-fail", nodeID: "node-ch7", image: "broken:1",
		current: "failed", desired: "shutdown", slot: &slot, createdAt: base.Add(time.Minute),
	})
	// Swarm's replacement takes the failed attempt's slot and is the newest task in it.
	seedTask(t, queries, &taskSeed{
		id: "task-waiting", serviceID: "svc-fail", image: "broken:1",
		current: "pending", desired: "running", slot: &slot, createdAt: base.Add(2 * time.Minute),
	})

	seedService(t, queries, &serviceSeed{
		id: "svc-live", name: "healthy", mode: "replicated", image: "healthy:1",
		desired: 1, running: 1,
	})
	seedTask(t, queries, &taskSeed{
		id: "task-live", serviceID: "svc-live", nodeID: "node-ch7", image: "healthy:1",
		current: "running", desired: "running",
	})
	seedTask(t, queries, &taskSeed{
		id: "task-moved", serviceID: "svc-live", nodeID: "node-old", image: "healthy:1",
		current: "shutdown", desired: "shutdown",
	})

	// Scaled to zero on purpose: its retained task ran on node-old, which is history, not placement.
	seedService(t, queries, &serviceSeed{
		id: "svc-zero", name: "parked", mode: "replicated", image: "parked:1",
	})
	seedTask(t, queries, &taskSeed{
		id: "task-parked", serviceID: "svc-zero", nodeID: "node-old", image: "parked:1",
		current: "shutdown", desired: "shutdown", slot: &slot, createdAt: base,
	})

	byName := map[string]workloadJSON{}
	for _, item := range listWorkloads(t, queries, "").Items {
		byName[item.Name] = item
	}

	if got := strings.Join(byName["broken"].Nodes, ","); got != "ch7" {
		t.Errorf("failing service nodes = %q, want ch7, the node of its newest attempt", got)
	}

	if got := strings.Join(byName["healthy"].Nodes, ","); got != "ch7" {
		t.Errorf("placed service nodes = %q, want only the live task's node", got)
	}

	if got := byName["parked"].Nodes; len(got) != 0 {
		t.Errorf("scaled-to-zero service nodes = %v, want none", got)
	}

	// The node filter agrees with the chips: a card that names ch7 is found under ch7, and nothing
	// is found under a node only retired or replaced attempts ran on.
	filtered := listWorkloads(t, queries, "?node=node-ch7&sort=name")
	if got := strings.Join(namesOf(filtered.Items), ","); got != "broken,healthy" {
		t.Errorf("node-ch7 workloads = %q, want broken,healthy", got)
	}

	if got := namesOf(listWorkloads(t, queries, "?node=node-old").Items); len(got) != 0 {
		t.Errorf("node-old workloads = %v, want none", got)
	}
}

// TestWorkloads_SameProjectOnTwoAgentsStaysSeparate: a project name is not an identity. Two nodes
// each running a project called "media" are running two unrelated projects, and collapsing them
// would offer an action against one node's containers from the other node's card.
func TestWorkloads_SameProjectOnTwoAgentsStaysSeparate(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedNamedAgent(t, queries, "agent-1", "host-1", "online")
	seedNamedAgent(t, queries, "agent-2", "host-2", "online")

	seedContainerOn(t, queries, "agent-1", &containerSeed{
		id: "ctr-a", name: "media-web-a", project: "media", service: "web",
		image: "nginx:1", status: "running",
	})
	seedContainerOn(t, queries, "agent-2", &containerSeed{
		id: "ctr-b", name: "media-web-b", project: "media", service: "web",
		image: "nginx:1", status: "running",
	})

	items := listWorkloads(t, queries, "").Items

	if len(items) != 2 {
		t.Fatalf("workloads = %d (%v), want one per agent", len(items), namesOf(items))
	}

	if items[0].ID == items[1].ID {
		t.Errorf("two agents' projects share an id (%q): each must address its own containers",
			items[0].ID)
	}

	for _, item := range items {
		if item.ReplicasRunning == nil || *item.ReplicasRunning != 1 {
			t.Errorf("%s counts %v instances, want 1: the other node's container is not its own",
				item.Name, item.ReplicasRunning)
		}
	}
}

// TestWorkloads_ProjectLabelOnlyIsStandalone: both labels or neither. A project label alone does
// not mean Compose owns the container — anything can set it — and treating it as a Compose service
// would name a service nobody declared.
func TestWorkloads_ProjectLabelOnlyIsStandalone(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")

	seedContainer(t, queries, &containerSeed{
		id: "ctr-project-only", name: "media-orphan", project: "media",
		image: "nginx:1", status: "running",
	})
	seedContainer(t, queries, &containerSeed{
		id: "ctr-service-only", name: "service-only", service: "web",
		image: "nginx:1", status: "running",
	})

	items := listWorkloads(t, queries, "").Items

	if len(items) != 2 {
		t.Fatalf("workloads = %d (%v), want both as standalone", len(items), namesOf(items))
	}

	for _, item := range items {
		if item.Type != typeStandalone {
			t.Errorf("%s = %q, want standalone: one Compose label is not ownership",
				item.Name, item.Type)
		}

		if item.Project != nil {
			t.Errorf("%s reports project %q: a standalone container has no Compose project",
				item.Name, *item.Project)
		}
	}
}

// TestWorkloads_ChipFilteringSurvivesPagination: the chip decides the set, the page decides how
// much of it comes back, and the counts describe the set. Getting that order wrong reports a page
// as though it were the cluster — the defect the whole endpoint exists to remove.
func TestWorkloads_ChipFilteringSurvivesPagination(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")

	for _, spec := range []struct {
		id, name, status string
	}{
		{"ctr-1", "alpha", "dead"},
		{"ctr-2", "beta", "dead"},
		{"ctr-3", "gamma", "running"},
		{"ctr-4", "delta", "running"},
	} {
		seedContainer(t, queries, &containerSeed{
			id: spec.id, name: spec.name, image: "nginx:1", status: spec.status,
		})
	}

	page := listWorkloads(t, queries, "?chip=needsAttention&limit=1")

	if len(page.Items) != 1 {
		t.Fatalf("items = %d, want the one-item page", len(page.Items))
	}

	if page.Items[0].Status != statusFailed {
		t.Errorf("status = %q, want a failed workload: the chip filters before the page is cut",
			page.Items[0].Status)
	}

	if page.Total != 2 {
		t.Errorf("total = %d, want 2 — the workloads the chip matched, not the page or everything",
			page.Total)
	}

	// The counts sit next to the chips and must describe the same set whichever chip is active.
	if page.Counts.All != 4 || page.Counts.NeedsAttention != 2 {
		t.Errorf("counts = %+v, want all 4 / needsAttention 2 regardless of the active chip",
			page.Counts)
	}

	// And the second page continues the same filtered set rather than restarting it.
	second := listWorkloads(t, queries, "?chip=needsAttention&limit=1&offset=1")

	if len(second.Items) != 1 || second.Items[0].ID == page.Items[0].ID {
		t.Errorf("second page = %v, want the other matching workload", namesOf(second.Items))
	}
}

// --- helpers ---------------------------------------------------------------------------------

type containerSeed struct {
	id             string
	name           string
	project        string
	service        string
	image          string
	status         string
	labels         string
	swarmServiceID string
	swarmTaskID    string
	nodeID         string
	exitCode       *int64
	startError     string
	imageDigest    string
	oomKilled      bool
	health         string
}

func listWorkloads(t *testing.T, queries *db.Queries, query string) listJSON {
	t.Helper()

	hdl := workloads.New(queries, nil, nil)

	req := httptest.NewRequestWithContext(
		context.Background(), http.MethodGet, "/api/workloads"+query, http.NoBody,
	)
	rec := httptest.NewRecorder()
	hdl.List(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)

	return apitest.Decode[listJSON](t, rec)
}

func getWorkload(t *testing.T, queries *db.Queries, id string) *httptest.ResponseRecorder {
	t.Helper()

	hdl := workloads.New(queries, nil, nil)

	req := httptest.NewRequestWithContext(
		context.Background(), http.MethodGet, "/api/workloads/"+id, http.NoBody,
	)
	req = apitest.WithChiParam(req, "id", id)

	rec := httptest.NewRecorder()
	hdl.Get(rec, req)

	return rec
}

// seedAgent inserts the one agent every fixture in this file belongs to, in the given status.
func seedAgent(t *testing.T, queries *db.Queries, status string) {
	t.Helper()

	apitest.SeedAgent(t, queries, &db.InsertAgentParams{AgentID: apitest.DefaultAgentID})
	apitest.SetAgentStatus(t, queries, apitest.DefaultAgentID, status)
}

func seedContainer(t *testing.T, queries *db.Queries, seed *containerSeed) {
	t.Helper()

	seedContainerOn(t, queries, "agent-1", seed)
}

func seedContainerOn(t *testing.T, queries *db.Queries, agentID string, seed *containerSeed) {
	t.Helper()

	apitest.SeedContainer(t, queries, &db.UpsertContainerParams{
		ContainerID:    seed.id,
		AgentID:        sql.NullString{String: agentID, Valid: true},
		Name:           seed.name,
		ImageRef:       seed.image,
		Status:         seed.status,
		Labels:         sql.NullString{String: seed.labels, Valid: seed.labels != ""},
		ComposeProject: sql.NullString{String: seed.project, Valid: seed.project != ""},
		ComposeService: sql.NullString{String: seed.service, Valid: seed.service != ""},
		SwarmServiceID: sql.NullString{
			String: seed.swarmServiceID,
			Valid:  seed.swarmServiceID != "",
		},
		SwarmTaskID:  sql.NullString{String: seed.swarmTaskID, Valid: seed.swarmTaskID != ""},
		NodeID:       sql.NullString{String: seed.nodeID, Valid: seed.nodeID != ""},
		Error:        sql.NullString{String: seed.startError, Valid: seed.startError != ""},
		ExitCode:     exitCodeOf(seed.exitCode),
		OOMKilled:    sql.NullInt64{Int64: oomOf(seed.oomKilled), Valid: true},
		HealthStatus: sql.NullString{String: seed.health, Valid: seed.health != ""},
		ImageDigest:  sql.NullString{String: seed.imageDigest, Valid: seed.imageDigest != ""},
	})
}

// applyInstance reads a "state[/exit[/oom]]" instance spec into a seed.
func applyInstance(t *testing.T, seed *containerSeed, instance string) {
	t.Helper()

	parts := strings.Split(instance, "/")
	seed.status = parts[0]

	if len(parts) > 1 {
		code, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil {
			t.Fatalf("instance %q: %v", instance, err)
		}

		seed.exitCode = &code
	}

	seed.oomKilled = len(parts) > 2 && parts[2] == "oom"
}

func oomOf(killed bool) int64 {
	if killed {
		return 1
	}

	return 0
}

func exitCodeOf(code *int64) sql.NullInt64 {
	if code == nil {
		return sql.NullInt64{}
	}

	return sql.NullInt64{Int64: *code, Valid: true}
}

func namesOf(items []workloadJSON) []string {
	names := make([]string, 0, len(items))
	for idx := range items {
		names = append(names, items[idx].Name)
	}

	return names
}

func containsString(values []string, want string) bool {
	return slices.Contains(values, want)
}

type serviceSeed struct {
	id      string
	name    string
	mode    string
	image   string
	desired int64
	running int64
	labels  string
	rollout string
	stack   string
	created string
}

type taskSeed struct {
	id        string
	serviceID string
	nodeID    string
	image     string
	current   string
	desired   string
	container string
	// slot, createdAt and finishedAt are set when a test orders attempts or dates a failure.
	slot       *int64
	createdAt  time.Time
	finishedAt time.Time
}

func seedService(t *testing.T, queries *db.Queries, seed *serviceSeed) {
	t.Helper()

	apitest.SeedService(t, queries, &db.UpsertServiceParams{
		ServiceID:       seed.id,
		AgentID:         sql.NullString{String: "agent-1", Valid: true},
		Name:            seed.name,
		Mode:            seed.mode,
		ReplicasDesired: sql.NullInt64{Int64: seed.desired, Valid: true},
		ReplicasRunning: sql.NullInt64{Int64: seed.running, Valid: true},
		ImageRef:        seed.image,
		Labels:          sql.NullString{String: seed.labels, Valid: seed.labels != ""},
		UpdateState:     sql.NullString{String: seed.rollout, Valid: seed.rollout != ""},
		Stack:           sql.NullString{String: seed.stack, Valid: seed.stack != ""},
		CreatedAt:       sql.NullString{String: seed.created, Valid: seed.created != ""},
	})
}

func seedTask(t *testing.T, queries *db.Queries, seed *taskSeed) {
	t.Helper()

	err := queries.UpsertTask(context.Background(), &db.UpsertTaskParams{
		TaskID:    seed.id,
		ServiceID: sql.NullString{String: seed.serviceID, Valid: true},
		NodeID:    sql.NullString{String: seed.nodeID, Valid: seed.nodeID != ""},
		// The reporting manager, which is what the hub stamps here — deliberately not the agent on
		// the executing node, so a test reading this field would see the defect it must not have.
		AgentID:      sql.NullString{String: "agent-1", Valid: true},
		ImageRef:     seed.image,
		CurrentState: seed.current,
		DesiredState: seed.desired,
		ContainerID:  sql.NullString{String: seed.container, Valid: seed.container != ""},
		CollectedAt:  time.Now().UTC().Format(time.RFC3339),
		Slot:         nullSlot(seed.slot),
		CreatedAt:    nullTime(seed.createdAt),
		FinishedAt:   nullTime(seed.finishedAt),
	})
	if err != nil {
		t.Fatalf("seed task %q: %v", seed.id, err)
	}
}

func nullSlot(slot *int64) sql.NullInt64 {
	if slot == nil {
		return sql.NullInt64{}
	}

	return sql.NullInt64{Int64: *slot, Valid: true}
}

func nullTime(value time.Time) sql.NullString {
	if value.IsZero() {
		return sql.NullString{}
	}

	return sql.NullString{String: value.UTC().Format(time.RFC3339), Valid: true}
}

func seedNamedAgent(t *testing.T, queries *db.Queries, agentID, hostname, status string) {
	t.Helper()

	apitest.SeedAgent(t, queries, &db.InsertAgentParams{AgentID: agentID, Hostname: hostname})
	apitest.SetAgentStatus(t, queries, agentID, status)
}

// TestComposeRefreshAvailability walks the answers a Compose workload's node can give about
// whether it can refresh it.
//
// The three ways a capability report can be missing stay three different answers: an agent too old
// to report is permanent and actionable, one that has not reported for its live session is
// transient and resolves on its own, and one that reported and said no has a reason worth showing.
// Collapsing them would tell an operator to fix something that is about to fix itself.
func TestComposeRefreshAvailability(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		protocol   int
		capability *composecap.Capability
		// reportSession and liveSession are the fence: a report from a replaced connection
		// describes a session that no longer exists.
		reportSession string
		liveSession   string
		wantReason    string
	}{
		{
			name:          "eligible",
			protocol:      wire.ProtocolVersionComposeCapability,
			capability:    eligibleCapability(),
			reportSession: "session-1",
			liveSession:   "session-1",
			wantReason:    "",
		},
		{
			name:          "an agent that predates capability reporting",
			protocol:      0,
			capability:    nil,
			reportSession: "",
			liveSession:   "session-1",
			wantReason:    "This node's agent predates Compose refresh; upgrade the agent",
		},
		{
			name:          "an agent that has not reported yet",
			protocol:      wire.ProtocolVersionComposeCapability,
			capability:    nil,
			reportSession: "",
			liveSession:   "session-1",
			wantReason:    "This node's agent has not reported its Compose capability yet",
		},
		{
			name:          "a report from a replaced connection",
			protocol:      wire.ProtocolVersionComposeCapability,
			capability:    eligibleCapability(),
			reportSession: "session-old",
			liveSession:   "session-1",
			wantReason:    "This node's agent has not reported its Compose capability yet",
		},
		{
			name:     "a project the node says it cannot refresh",
			protocol: wire.ProtocolVersionComposeCapability,
			capability: &composecap.Capability{
				CapabilityComplete:  true,
				CredentialsComplete: true,
				// Normalized, the way composecap.Sanitize stores what an agent advertises: the lookup
				// is by canonical host, and Docker Hub's is index.docker.io however an image spelled it.
				CredentialHosts: []string{"index.docker.io"},
				Projects: []composecap.Project{{
					ProjectName: "media",
					Reason:      "the pinned Compose plugin is not usable",
				}},
			},
			reportSession: "session-1",
			liveSession:   "session-1",
			wantReason:    "The pinned Compose plugin is not usable",
		},
		{
			// Absent from a *complete* report: the node has no configuration for it, and the
			// configured entry is the authoritative gate.
			name:     "a project the node has no configuration for",
			protocol: wire.ProtocolVersionComposeCapability,
			capability: &composecap.Capability{
				CapabilityComplete:  true,
				CredentialsComplete: true,
				// Normalized, the way composecap.Sanitize stores what an agent advertises: the lookup
				// is by canonical host, and Docker Hub's is index.docker.io however an image spelled it.
				CredentialHosts: []string{"index.docker.io"},
			},
			reportSession: "session-1",
			liveSession:   "session-1",
			wantReason:    "The agent has no Compose configuration for this project",
		},
		{
			// Absent from an *incomplete* one says nothing at all, and presenting a truncation as a
			// decision would tell an operator to configure something that is already there.
			name:     "a project missing from a truncated report",
			protocol: wire.ProtocolVersionComposeCapability,
			capability: &composecap.Capability{
				CapabilityComplete:  false,
				CredentialsComplete: true,
				// Normalized, the way composecap.Sanitize stores what an agent advertises: the lookup
				// is by canonical host, and Docker Hub's is index.docker.io however an image spelled it.
				CredentialHosts: []string{"index.docker.io"},
			},
			reportSession: "session-1",
			liveSession:   "session-1",
			wantReason:    "This node's agent has not reported its Compose capability yet",
		},
		{
			// The image is private as far as the controller knows, and the node advertises no
			// credential for its registry. Dispatching would fail on the node.
			name:     "an image whose registry the node holds no credential for",
			protocol: wire.ProtocolVersionComposeCapability,
			capability: &composecap.Capability{
				CapabilityComplete:  true,
				CredentialsComplete: true,
				Projects: []composecap.Project{{
					ProjectName: "media", RefreshEligible: true,
				}},
			},
			reportSession: "session-1",
			liveSession:   "session-1",
			wantReason:    "The agent holds no registry credential for index.docker.io",
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			queries := dbtest.Queries(t)
			seedAgent(t, queries, "online")
			seedComposeCapabilityRow(t, queries, testCase.protocol,
				testCase.capability, testCase.reportSession)
			seedContainer(t, queries, &containerSeed{
				id: "cont-1", name: "media-web-1", project: "media", service: "web",
				image: "nginx:1", status: "running",
			})

			hdl := workloads.New(queries, nil, nil).
				WithRefresh(nil, nil, fakePresence{"agent-1": testCase.liveSession})

			wkl := getWorkloadJSON(t, hdl, workloadid.Compose("agent-1", "media", "web"))

			got := ""
			if wkl.RefreshBlocked != nil {
				got = *wkl.RefreshBlocked
			}

			if got != testCase.wantReason {
				t.Errorf("blocked reason = %q, want %q", got, testCase.wantReason)
			}
		})
	}
}

// eligibleCapability is a node that says yes to the media project and holds the credential its
// image would need.
func eligibleCapability() *composecap.Capability {
	return &composecap.Capability{
		CapabilityComplete:  true,
		CredentialsComplete: true,
		// Normalized, the way composecap.Sanitize stores what an agent advertises: the lookup is by
		// canonical host, and Docker Hub's is index.docker.io however an image spelled it.
		CredentialHosts: []string{"index.docker.io"},
		Projects: []composecap.Project{{
			ProjectName:     "media",
			RefreshEligible: true,
			Invocation: &composecap.Invocation{
				Plugin:      "/usr/libexec/docker/cli-plugins/docker-compose",
				WorkingDir:  "/srv/compose/media",
				ConfigFiles: []string{"compose.yaml"},
			},
		}},
	}
}

// TestComposeRefreshCommandIsTheOneThatWillRun: the confirmation an operator authorizes has to be
// the command the node runs, so it is rendered from the invocation that node reported through the
// same argv builder the child process is started with.
func TestComposeRefreshCommandIsTheOneThatWillRun(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")
	seedComposeCapabilityRow(t, queries,
		wire.ProtocolVersionComposeCapability, eligibleCapability(), "session-1")

	for _, id := range []string{"cont-1", "cont-2"} {
		seedContainer(t, queries, &containerSeed{
			id: id, name: "media-web-" + id, project: "media", service: "web",
			image: "nginx:1", status: "running",
		})
	}

	// A one-off `compose run` container carries the project's labels without being one of its
	// instances. Counting it would pin `--scale` to a number that is not what is deployed.
	seedContainer(t, queries, &containerSeed{
		id: "cont-oneoff", name: "media-web-run", project: "media", service: "web",
		image: "nginx:1", status: "running",
		labels: `{"` + composelabels.OneOff + `":"True"}`,
	})

	hdl := workloads.New(queries, nil, nil).
		WithRefresh(nil, nil, fakePresence{"agent-1": "session-1"})

	wkl := getWorkloadJSON(t, hdl, workloadid.Compose("agent-1", "media", "web"))

	want := []string{
		"/usr/libexec/docker/cli-plugins/docker-compose",
		"--project-name", "media",
		"--project-directory", "/srv/compose/media",
		"--file", "/srv/compose/media/compose.yaml",
		"up", "--detach", "--pull", "always", "--no-deps", "--no-build",
		"--scale", "web=2", "web",
	}

	if !slices.Equal(wkl.RefreshCommand, want) {
		t.Errorf("command =\n%v\nwant\n%v", wkl.RefreshCommand, want)
	}
}

// fakePresence answers which session an agent is connected on.
type fakePresence map[string]string

func (p fakePresence) CurrentSessionID(agentID string) (string, bool) {
	session, connected := p[agentID]

	return session, connected
}

// seedComposeCapabilityRow stores a capability report the way the hub stores one.
func seedComposeCapabilityRow(
	t *testing.T,
	queries *db.Queries,
	protocol int,
	capability *composecap.Capability,
	session string,
) {
	t.Helper()

	ctx := context.Background()

	err := queries.SetAgentProtocolVersion(ctx, "agent-1", protocol)
	if err != nil {
		t.Fatalf("set protocol version: %v", err)
	}

	if capability == nil {
		return
	}

	encoded, err := json.Marshal(capability)
	if err != nil {
		t.Fatalf("encode capability: %v", err)
	}

	err = queries.UpdateAgentComposeCapability(ctx, &db.UpdateAgentComposeCapabilityParams{
		AgentID:        "agent-1",
		SessionID:      session,
		CapabilityJSON: string(encoded),
		ReportedAt:     time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("store capability: %v", err)
	}
}

// getWorkloadJSON reads one workload through the handler.
func getWorkloadJSON(t *testing.T, hdl *workloads.Handler, id string) workloadJSON {
	t.Helper()

	req := httptest.NewRequestWithContext(
		context.Background(), http.MethodGet, "/api/workloads/"+id, http.NoBody,
	)
	req = apitest.WithChiParam(req, "id", id)

	rec := httptest.NewRecorder()
	hdl.Get(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)

	return apitest.Decode[workloadJSON](t, rec)
}

// TestRefreshDigestRejectsANonComposeTarget: this endpoint is for Compose workloads. A Swarm
// service has its own, with a different operation behind it, and a standalone container has no
// declaration for a re-resolved digest to land in — so a request for either is a request Runhold
// cannot honestly accept, not one it should silently reroute.
func TestRefreshDigestRejectsANonComposeTarget(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)

	for _, testCase := range []struct {
		name string
		id   string
	}{
		{name: "a Swarm service", id: "svc-1"},
		{name: "a standalone container", id: workloadid.Standalone("agent-1", "cont-1")},
		{name: "not an identity at all", id: "cmp_not-base64"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			rec := postRefreshDigest(t, queries, testCase.id)

			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400 (%s)", rec.Code, rec.Body.String())
			}
		})
	}
}

// TestRefreshDigestNeedsADispatcher: a controller with no dispatcher cannot run anything on a node,
// and says so rather than accepting an operation that would never happen.
func TestRefreshDigestNeedsADispatcher(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)

	rec := postRefreshDigest(t, queries, workloadid.Compose("agent-1", "media", "web"))

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503 (%s)", rec.Code, rec.Body.String())
	}
}

func postRefreshDigest(
	t *testing.T,
	queries *db.Queries,
	id string,
) *httptest.ResponseRecorder {
	t.Helper()

	hdl := workloads.New(queries, nil, nil)

	req := httptest.NewRequestWithContext(
		context.Background(), http.MethodPost, "/api/workloads/"+id+"/refresh-digest", http.NoBody,
	)

	req = apitest.WithChiParam(req, "id", id)

	rec := httptest.NewRecorder()
	hdl.RefreshDigest(rec, req)

	return rec
}

func recordAction(
	t *testing.T,
	queries *db.Queries,
	targetType audit.TargetType,
	targetID string,
	at time.Time,
) {
	t.Helper()

	err := audit.New(queries).Record(context.Background(), &audit.Event{
		OperationID: fmt.Sprintf("op-%s-%s-%d", targetType, targetID, at.Unix()),
		Trigger:     audit.TriggerManual,
		Actor:       "alice",
		TargetType:  targetType,
		TargetID:    targetID,
		Action:      "restart",
		Result:      audit.ResultSuccess,
		StartedAt:   at,
	})
	if err != nil {
		t.Fatalf("record audit event: %v", err)
	}
}

// A Swarm service reports its stack as its project, so stacks group, filter and sort beside Compose
// projects; a service outside any stack has none.
func TestWorkloads_SwarmStackIsTheProject(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")
	seedService(t, queries, &serviceSeed{
		id:      "svc-api",
		name:    "edge_api",
		mode:    "replicated",
		image:   "api:1",
		desired: 1,
		running: 1,
		stack:   "edge",
	})
	seedService(t, queries, &serviceSeed{
		id: "svc-loose", name: "loose", mode: "replicated", image: "api:1", desired: 1, running: 1,
	})
	seedContainer(t, queries, &containerSeed{
		id:      "ctr-web",
		name:    "media-web-1",
		project: "media",
		service: "web",
		image:   "nginx:1",
		status:  "running",
	})

	list := listWorkloads(t, queries, "?sort=project")

	if got := namesOf(list.Items); !slices.Equal(got, []string{"edge_api", "web", "loose"}) {
		t.Errorf(
			"project order = %v, want the stack and the project first, the unstacked service last",
			got,
		)
	}

	if !slices.Equal(list.Projects, []string{"edge", "media"}) {
		t.Errorf("projects = %v, want the stack beside the Compose project", list.Projects)
	}

	facet := map[string]int{}
	for _, entry := range list.Facets.Projects {
		facet[entry.Value] = entry.Count
	}

	if facet["edge"] != 1 || facet["media"] != 1 {
		t.Errorf("project facet = %v, want the stack counted", list.Facets.Projects)
	}

	filtered := listWorkloads(t, queries, "?project=edge")
	if got := namesOf(filtered.Items); !slices.Equal(got, []string{"edge_api"}) {
		t.Errorf("project=edge = %v, want the stack's service", got)
	}
}

// A Swarm workload's createdAt is its service's own creation time, and null when the agent that
// reported the service predates reporting it -- never the collection time standing in for it.
func TestWorkloads_SwarmCreatedAtIsTheServices(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")
	seedService(t, queries, &serviceSeed{
		id: "svc-known", name: "known", mode: "replicated", image: "api:1", desired: 1, running: 1,
		created: "2026-04-02T09:30:00Z",
	})
	seedService(t, queries, &serviceSeed{
		id:      "svc-unknown",
		name:    "unknown",
		mode:    "replicated",
		image:   "api:1",
		desired: 1,
		running: 1,
	})

	byName := map[string]workloadJSON{}
	for _, item := range listWorkloads(t, queries, "").Items {
		byName[item.Name] = item
	}

	known := byName["known"].CreatedAt
	if known == nil || *known != "2026-04-02T09:30:00Z" {
		t.Errorf("known createdAt = %v, want 2026-04-02T09:30:00Z", known)
	}

	if unknown := byName["unknown"].CreatedAt; unknown != nil {
		t.Errorf("unknown createdAt = %q, want null", *unknown)
	}
}

// Last action is the newest audit event against the workload or any instance behind it: a restart of
// one Swarm task container, or of one Compose container, is something done to the workload.
func TestWorkloads_SortByLastAction(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")

	seedService(t, queries, &serviceSeed{
		id:      "svc-own",
		name:    "own-action",
		mode:    "replicated",
		image:   "api:1",
		desired: 1,
		running: 1,
	})
	seedService(t, queries, &serviceSeed{
		id:      "svc-task",
		name:    "task-action",
		mode:    "replicated",
		image:   "api:1",
		desired: 1,
		running: 1,
	})
	seedTask(t, queries, &taskSeed{
		id:        "task-1",
		serviceID: "svc-task",
		image:     "api:1",
		current:   "running",
		desired:   "running",
		container: "ctr-task-1",
	})
	seedContainer(t, queries, &containerSeed{
		id:      "ctr-web",
		name:    "media-web-1",
		project: "media",
		service: "web",
		image:   "nginx:1",
		status:  "running",
	})
	seedContainer(t, queries, &containerSeed{
		id: "ctr-solo", name: "untouched", image: "redis:7", status: "running",
	})

	base := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	recordAction(t, queries, audit.TargetService, "svc-own", base)
	recordAction(t, queries, audit.TargetService, "svc-task", base.Add(-time.Hour))
	recordAction(t, queries, audit.TargetContainer, "ctr-task-1", base.Add(2*time.Hour))
	recordAction(t, queries, audit.TargetContainer, "ctr-web", base.Add(time.Hour))

	list := listWorkloads(t, queries, "?sort=lastAction")

	want := []string{"task-action", "web", "own-action", "untouched"}
	if got := namesOf(list.Items); !slices.Equal(got, want) {
		t.Errorf("lastAction order = %v, want %v", got, want)
	}
}

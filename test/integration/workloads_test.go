//go:build integration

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

package integration_test

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/moby/moby/api/types/container"
	rawdocker "github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/composelabels"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/testenv"
	"github.com/leinardi/runhold/test/integration/fixtures"
)

// terminalWait bounds the exec round trip: dial, probe a shell, run, exit.
const terminalWait = 30 * time.Second

type workloadJSON struct {
	ID       string   `json:"id"`
	Type     string   `json:"type"`
	Name     string   `json:"name"`
	Project  *string  `json:"project"`
	Status   string   `json:"status"`
	Running  *int64   `json:"replicasRunning"`
	Desired  *int64   `json:"replicasDesired"`
	ImageRef string   `json:"imageRef"`
	Nodes    []string `json:"nodes"`
	Stale    bool     `json:"stale"`
}

type workloadListJSON struct {
	Items    []workloadJSON `json:"items"`
	Total    int            `json:"total"`
	Projects []string       `json:"projects"`
}

// TestWorkloads_ComposeProjection is the acceptance case for v0.6 Phase 4, run against a real Docker
// daemon rather than seeded rows.
//
// Compose containers are ordinary containers wearing Compose's labels — that is all the Engine
// knows about a Compose project, and all Runhold reads. So the projection is exercised the way the
// product meets it: two labeled containers on one node must become one workload with two
// instances, addressable by the id the list hands out, actionable per instance through the
// container endpoints, and marked stale the moment the agent that owns them goes away.
func TestWorkloads_ComposeProjection(t *testing.T) {
	requireCluster(t)

	// Terminal enabled: a Compose instance's terminal is the container exec path, and a controller
	// with terminal disabled would prove only that the feature flag works.
	fix, _ := newController(t, &controllerOpts{
		terminal: config.TerminalConfig{
			Enabled:             true,
			DefaultShells:       []string{"/bin/sh"},
			MaxSessionLifetime:  2 * time.Minute,
			MaxSessions:         8,
			MaxSessionsPerOwner: 8,
			MaxSessionsPerAgent: 8,
		},
	})

	rawCli := clusterClient(t)

	project := testenv.ResourceName(cluster.Spec.EnvID, "media")

	// Two instances of one Compose service, plus a container carrying only the project label. The
	// third is the case the grouping rule turns on: a project label alone does not mean Compose
	// owns the container — anything can set it — so it must stay standalone rather than joining a
	// service it is not part of.
	pullTestImage(t, rawCli, fixtures.NginxReplicatedImage)

	firstID := createComposeContainer(t, rawCli,
		testenv.ResourceName(cluster.Spec.EnvID, "media-web-1"), project, "web",
		fixtures.NginxReplicatedImage)
	createComposeContainer(t, rawCli,
		testenv.ResourceName(cluster.Spec.EnvID, "media-web-2"), project, "web",
		fixtures.NginxReplicatedImage)
	orphanName := testenv.ResourceName(cluster.Spec.EnvID, "media-orphan")
	createComposeContainer(t, rawCli, orphanName, project, "", fixtures.NginxReplicatedImage)

	agentID, rawToken := fix.enroll(t, cluster.Manager.Name)
	stopAgent := launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	// --- the two labeled containers become one workload with two instances ------------------
	var composeWorkload workloadJSON

	grouped := poll(t, inventoryWait, func() bool {
		var list workloadListJSON

		fix.get(t, "/api/workloads?limit=200", &list)

		for _, item := range list.Items {
			if item.Type != "compose" || item.Project == nil || *item.Project != project {
				continue
			}

			if item.Running != nil && *item.Running == 2 {
				composeWorkload = item

				return true
			}
		}

		return false
	})
	require.True(t, grouped,
		"the two labeled containers must project as one Compose workload within %s", inventoryWait)

	assert.Equal(t, "web", composeWorkload.Name,
		"a Compose workload is named by its service, not by a container")
	assert.False(t, composeWorkload.Stale, "an online agent's workload must not read as stale")
	assert.NotEmpty(t, composeWorkload.Nodes, "the projection resolves the node it runs on")

	// The id the list hands out is the id the detail endpoint takes: a link the UI mints from one
	// must resolve on the other, which is the whole point of the encoded identity.
	var fetched workloadJSON

	status := fix.get(t, "/api/workloads/"+composeWorkload.ID, &fetched)
	require.Equal(t, http.StatusOK, status, "the id from the list must resolve on the detail route")
	assert.Equal(t, composeWorkload.ID, fetched.ID)

	// --- a project label alone is not Compose ownership --------------------------------------
	var list workloadListJSON

	fix.get(t, "/api/workloads?limit=200", &list)

	// The named container, not "some standalone workload exists": the rule is about this container,
	// and a cluster always holds others that would satisfy a looser check.
	orphan := findWorkload(t, list, orphanName)

	assert.Equal(t, "standalone", orphan.Type,
		"a container carrying only a project label is not a Compose service")
	assert.Nil(t, orphan.Project,
		"a standalone container reports no Compose project, whatever it is labeled with")

	// And the project itself has exactly one Compose workload — the service that really declared
	// one. A regression that named the orphan after its project would add a second.
	composeNames := []string{}

	for _, item := range list.Items {
		if item.Type == "compose" && item.Project != nil && *item.Project == project {
			composeNames = append(composeNames, item.Name)
		}
	}

	assert.Equal(t, []string{"web"}, composeNames,
		"the project must project exactly one Compose service")
	assert.Contains(t, list.Projects, project,
		"the envelope's project list must offer the project the picker filters by")

	// --- instance actions run against the container endpoints --------------------------------
	code, body := fix.request(t, http.MethodPost, "/api/containers/"+firstID+"/restart", nil)
	require.Equalf(t, http.StatusAccepted, code,
		"restarting one instance must be accepted: %s", string(body))

	// --- logs stream from the instance --------------------------------------------------------
	//
	// The Instances section opens logs against the container a row names, so what has to work is
	// the container log stream for a Compose-labeled container — a workload-level stream does not
	// exist for this kind and must not be what the test proves.
	var streamResp struct {
		StreamID string `json:"streamId"`
	}

	fix.mustPost(t, "/api/containers/"+firstID+"/logs", nil, http.StatusOK, &streamResp)
	require.NotEmpty(t, streamResp.StreamID, "a Compose instance's logs must open a stream")

	// --- terminal attaches to the instance ----------------------------------------------------
	wsCtx, wsCancel := context.WithTimeout(t.Context(), terminalWait)
	defer wsCancel()

	wsURL := terminalWSURL(fix.baseURL, firstID, url.Values{"cmd": {"/bin/echo hello"}})

	//nolint:bodyclose // the body is hijacked by the WebSocket library after upgrade
	conn, _, dialErr := websocket.Dial(wsCtx, withTicket(wsCtx, t, wsURL), nil)
	require.NoError(t, dialErr, "dial the terminal WS for a Compose instance")

	defer func() { _ = conn.CloseNow() }()

	frames, output := drainTerminalSession(t, wsCtx, conn)

	require.NotEmpty(t, frames, "the terminal must produce frames for a Compose instance")
	assert.Contains(t, output, "hello",
		"the exec runs inside the Compose instance and its stdout reaches the browser")
	assert.Equal(t, "exit", frames[len(frames)-1].Type,
		"the session must end with an exit frame, not an error")

	// --- the agent goes away: the workload stays visible and is marked stale ------------------
	stopAgent()

	wentStale := poll(t, inventoryWait, func() bool {
		var after workloadListJSON

		fix.get(t, "/api/workloads?limit=200", &after)

		for _, item := range after.Items {
			if item.ID == composeWorkload.ID {
				return item.Stale
			}
		}

		return false
	})
	require.True(
		t,
		wentStale,
		"a workload whose agent is gone must stay listed and read as stale within %s",
		inventoryWait,
	)
}

// findWorkload returns the workload with the given name, failing the test when it is absent.
func findWorkload(t *testing.T, list workloadListJSON, name string) workloadJSON {
	t.Helper()

	for idx := range list.Items {
		if list.Items[idx].Name == name {
			return list.Items[idx]
		}
	}

	t.Fatalf("workload %q is not in the projection", name)

	return workloadJSON{}
}

// createComposeContainer starts a running container wearing Compose's labels.
//
// An empty service label leaves the container carrying the project label only — which is a
// container anything could have labeled, not a member of a Compose service.
//
// The image is the caller's, because it is not incidental: the refresh matrix answers on the
// image's own update policy before it answers on anything Compose-shaped, so a case about Compose
// identity has to run on a tag no policy rule preempts.
func createComposeContainer(
	t *testing.T,
	cli *rawdocker.Client,
	name, project, service, image string,
) string {
	t.Helper()

	labels := map[string]string{composelabels.Project: project}
	if service != "" {
		labels[composelabels.Service] = service
	}

	resp, err := cli.ContainerCreate(t.Context(), rawdocker.ContainerCreateOptions{
		Config:     &container.Config{Image: image, Labels: labels},
		HostConfig: &container.HostConfig{},
		Name:       name,
	})
	require.NoError(t, err, "create container %q", name)
	t.Cleanup(func() { forceRemoveContainer(cli, resp.ID) })

	_, err = cli.ContainerStart(t.Context(), resp.ID, rawdocker.ContainerStartOptions{})
	require.NoError(t, err, "start container %q", name)

	return resp.ID
}

// TestWorkloads_SwarmServiceCreatedAt pins a Swarm service's creation time end to end: the value
// the engine reports as the service's Meta.CreatedAt must be what the controller stores and
// serves, carried from the agent's collector over the wire. Nothing below the engine can prove the collector reads
// the right field, and a wrong one -- the collection time above all -- would read as plausible.
func TestWorkloads_SwarmServiceCreatedAt(t *testing.T) {
	requireCluster(t)

	fix, _ := newController(t, nil)

	serviceID := fixtures.DeployNginxReplicatedBare(t, cluster)

	rawCli := clusterClient(t)

	inspected, err := rawCli.ServiceInspect(
		t.Context(),
		serviceID,
		rawdocker.ServiceInspectOptions{},
	)
	require.NoError(t, err, "inspect service %s", serviceID)

	want := inspected.Service.CreatedAt.UTC().Format(time.RFC3339)

	agentID, rawToken := fix.enroll(t, cluster.Manager.Name)
	launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	var got string

	stored := poll(t, inventoryWait, func() bool {
		svc, getErr := fix.queries.GetServiceByID(t.Context(), serviceID)
		if getErr != nil {
			return false
		}

		got = svc.CreatedAt.String

		return svc.CreatedAt.Valid
	})
	require.True(
		t,
		stored,
		"service %s must be stored with a creation time within %s",
		serviceID,
		inventoryWait,
	)
	assert.Equal(t, want, got, "stored createdAt must be the engine's Meta.CreatedAt")

	var served struct {
		CreatedAt *string `json:"createdAt"`
	}

	status := fix.get(t, "/api/services/"+serviceID, &served)
	require.Equal(t, http.StatusOK, status, "GET /api/services/%s", serviceID)
	require.NotNil(t, served.CreatedAt, "the served service must carry a createdAt")
	assert.Equal(t, want, *served.CreatedAt, "served createdAt must be the engine's Meta.CreatedAt")
}

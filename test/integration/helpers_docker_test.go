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
	"io"
	"strings"
	"testing"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/swarm"
	rawdocker "github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/testenv"
	"github.com/leinardi/runhold/test/integration/fixtures"
)

const alpineImage = "alpine:3.19"

// distrolessImage is a genuinely shell-less image (FROM scratch, single static binary) used to
// test the real distroless/no-shell terminal path. Its default entrypoint blocks forever with no
// config needed, so it works as a deploy target with no Command override.
const distrolessImage = "registry.k8s.io/pause:3.9"

// containerRegisterWait bounds how long a freshly (re-)enrolled agent's inventory snapshot takes
// to reach the controller. It's more generous than the shared inventoryWait because the terminal
// tests enroll a fresh agent per subtest (one per TerminalConfig variant), and repeated Swarm
// service/task churn against a single DinD manager measurably slows each subsequent snapshot.
const containerRegisterWait = 60 * time.Second

// serviceReapWait bounds how long deployService's cleanup waits for Swarm to reap a removed
// service's tasks.
const serviceReapWait = 20 * time.Second

// dockerClient is a Docker client for the daemon at host, closed when the test ends.
func dockerClient(t *testing.T, host string) *rawdocker.Client {
	t.Helper()

	cli, err := rawdocker.New(rawdocker.WithHost(host))
	require.NoError(t, err, "create a Docker client for %s", host)
	t.Cleanup(func() { _ = cli.Close() })

	return cli
}

// clusterClient is a Docker client for the global cluster manager's daemon.
func clusterClient(t *testing.T) *rawdocker.Client {
	t.Helper()

	return dockerClient(t, cluster.Manager.DockerHost)
}

// deployOpts tunes the service deployService creates.
type deployOpts struct {
	// cmd overrides the image's command. When set it is expected to end in a long sleep so the
	// task stays Running for the duration of the test regardless of Swarm's restart policy.
	cmd []string
	// logDriver, when set, replaces the daemon's default log driver.
	logDriver string
	// bare creates the service with only its image: no stop grace period, no manager placement
	// pin, and no wait for Swarm to reap its tasks on cleanup. It is for services whose tasks are
	// never expected to run, such as images in the in-process registry that DinD cannot pull. It
	// cannot be combined with cmd or logDriver, which only shape a task that runs.
	bare bool
	// replicas is how many tasks the service runs; 0 means one.
	replicas uint64
}

// deployService creates a replicated service running imageRef, shaped by opts, and returns its
// Docker service ID. It runs one replica unless opts.replicas says otherwise.
func deployService(
	t *testing.T,
	cl *testenv.Cluster,
	baseName, imageRef string,
	opts deployOpts,
) string {
	t.Helper()

	require.False(t, opts.bare && (len(opts.cmd) > 0 || opts.logDriver != ""),
		"deployOpts.bare creates an image-only service and cannot take cmd or logDriver")

	cli := dockerClient(t, cl.Manager.DockerHost)

	taskSpec := swarm.TaskSpec{
		ContainerSpec: &swarm.ContainerSpec{Image: imageRef},
	}
	if !opts.bare {
		taskSpec = runningTaskSpec(imageRef, opts)
	}

	replicas := max(opts.replicas, 1)
	spec := swarm.ServiceSpec{
		Annotations: swarm.Annotations{
			Name:   testenv.ResourceName(cl.Spec.EnvID, baseName),
			Labels: map[string]string{testenv.LabelEnvID: cl.Spec.EnvID},
		},
		TaskTemplate: taskSpec,
		Mode: swarm.ServiceMode{
			Replicated: &swarm.ReplicatedService{Replicas: &replicas},
		},
	}

	resp, err := cli.ServiceCreate(t.Context(), rawdocker.ServiceCreateOptions{Spec: spec})
	require.NoError(t, err, "create service %q", spec.Name)

	svcID := resp.ID

	t.Cleanup(func() {
		_, rmErr := cli.ServiceRemove(context.Background(), svcID, rawdocker.ServiceRemoveOptions{})
		if rmErr != nil {
			t.Logf("cleanup: remove service %s: %v", svcID, rmErr)

			return
		}

		if opts.bare {
			return
		}

		waitServiceTasksReaped(t, cli, svcID)
	})

	return svcID
}

// runningTaskSpec is the task template for a service whose task is expected to reach Running.
func runningTaskSpec(imageRef string, opts deployOpts) swarm.TaskSpec {
	// The test commands run as `sh -c "...; sleep 3600"`, and sh as PID 1 ignores SIGTERM. Without
	// an explicit grace period every removal waits out Swarm's default 10s stop timeout before the
	// task is killed. This is a test-only helper, so it authors no real deployment intent.
	stopGrace := 1 * time.Second
	taskSpec := swarm.TaskSpec{
		ContainerSpec: &swarm.ContainerSpec{
			Image:           imageRef,
			Command:         opts.cmd,
			StopGracePeriod: &stopGrace,
		},
		// Every caller enrolls its agent against cluster.Manager.DockerHost only (see
		// setupTerminalController in terminal_test.go and launchAgent in
		// helpers_agent_test.go), so a task scheduled onto a worker node
		// is invisible to that agent's local container list — it never appears in
		// /api/containers no matter how long waitControllerHasContainer polls. Pin to the
		// manager so scheduling is deterministic instead of failing ~2/3 of the time on this
		// 1-manager/2-worker test cluster.
		Placement: &swarm.Placement{Constraints: []string{"node.role==manager"}},
	}

	if opts.logDriver != "" {
		taskSpec.LogDriver = &swarm.Driver{Name: opts.logDriver}
	}

	return taskSpec
}

// waitServiceTasksReaped waits, logging rather than failing, until Swarm has reaped every task
// of the already-removed service svcID.
func waitServiceTasksReaped(t *testing.T, cli *rawdocker.Client, svcID string) {
	t.Helper()

	// Wait for Swarm to fully reap the service's tasks before returning: a task lingering
	// past ServiceRemove references a service row that will never exist in the next
	// subtest's fresh DB, which fails inventory-snapshot FK validation (tasks upsert before
	// containers — see hub.snapshotSteps) and can starve that subtest's container lookup.
	//
	// The list is deliberately unfiltered: Docker resolves a "service" filter by
	// looking the service up first, so once ServiceRemove has succeeded every filtered call
	// fails with "service not found" and the loop can never observe an empty result. Count the
	// service's tasks client-side instead.
	reaped := poll(t, serviceReapWait, func() bool {
		tasks, listErr := cli.TaskList(context.Background(), rawdocker.TaskListOptions{})
		if listErr != nil {
			return false
		}

		for idx := range tasks.Items {
			if tasks.Items[idx].ServiceID == svcID {
				return false
			}
		}

		return true
	})
	if !reaped {
		t.Logf("cleanup: tasks for service %s did not clear within %s", svcID, serviceReapWait)
	}
}

// waitContainerID polls the Docker engine directly until serviceID has a Running task with a
// container ID, and returns that container ID.
func waitContainerID(t *testing.T, cl *testenv.Cluster, serviceID string) string {
	t.Helper()

	cli := dockerClient(t, cl.Manager.DockerHost)

	var containerID string

	ok := poll(t, containerRegisterWait, func() bool {
		tasks, listErr := cli.TaskList(t.Context(), rawdocker.TaskListOptions{
			Filters: make(rawdocker.Filters).Add("service", serviceID),
		})
		if listErr != nil {
			return false
		}

		for idx := range tasks.Items {
			task := &tasks.Items[idx]
			if task.Status.State == swarm.TaskStateRunning &&
				task.Status.ContainerStatus != nil &&
				task.Status.ContainerStatus.ContainerID != "" {
				containerID = task.Status.ContainerStatus.ContainerID

				return true
			}
		}

		return false
	})
	require.True(
		t,
		ok,
		"service %s: container did not reach running state within %s",
		serviceID,
		containerRegisterWait,
	)

	return containerID
}

// waitDockerLogsContain polls the container's raw Docker logs directly (bypassing Runhold)
// until substr appears, confirming the container has actually written the expected output.
func waitDockerLogsContain(t *testing.T, cl *testenv.Cluster, containerID, substr string) {
	t.Helper()

	cli := dockerClient(t, cl.Manager.DockerHost)

	ok := poll(t, containerRegisterWait, func() bool {
		reader, logErr := cli.ContainerLogs(
			t.Context(),
			containerID,
			rawdocker.ContainerLogsOptions{
				ShowStdout: true,
				Tail:       "all",
			},
		)
		if logErr != nil {
			return false
		}
		defer func() { _ = reader.Close() }()

		data, readErr := io.ReadAll(reader)

		return readErr == nil && strings.Contains(string(data), substr)
	})
	require.True(
		t,
		ok,
		"container %s logs did not contain %q within %s",
		containerID,
		substr,
		containerRegisterWait,
	)
}

// waitControllerHasContainer polls the controller's own inventory until containerID has been
// collected by the agent.
func waitControllerHasContainer(t *testing.T, fix *ctrlFixture, containerID string) {
	t.Helper()

	ok := poll(t, containerRegisterWait, func() bool {
		var result struct {
			Items []struct {
				ContainerID string `json:"containerId"`
			} `json:"items"`
		}

		fix.get(t, "/api/containers", &result)

		for _, item := range result.Items {
			if item.ContainerID == containerID {
				return true
			}
		}

		return false
	})
	require.True(
		t,
		ok,
		"container %s must appear in /api/containers within %s",
		containerID,
		containerRegisterWait,
	)
}

// containerByID finds one container in an inventory listing.
func containerByID(
	listed []dockerclient.ContainerInfo,
	id string,
) (dockerclient.ContainerInfo, bool) {
	for idx := range listed {
		if listed[idx].ContainerID == id {
			return listed[idx], true
		}
	}

	return dockerclient.ContainerInfo{}, false
}

// pullTestImage makes sure ref is present on the Docker daemon reachable via cli. It inspects
// first and pulls (draining the pull stream to completion) only when the image is absent; an
// inspect failure that is not a not-found fails the test.
func pullTestImage(t *testing.T, cli *rawdocker.Client, ref string) {
	t.Helper()

	// A pull always round-trips to the registry, even for an image the daemon already has, and the
	// fixtures pull the same handful of public tags dozens of times per run. Inspect first and skip
	// the pull when the image is present. Only a genuine not-found means "pull it"; any other
	// inspect failure is a real problem and must not be mistaken for a cache hit.
	_, inspectErr := cli.ImageInspect(t.Context(), ref)
	if inspectErr == nil {
		return
	}

	if !errdefs.IsNotFound(inspectErr) {
		require.NoError(t, inspectErr, "inspect image %q", ref)
	}

	rc, err := cli.ImagePull(t.Context(), ref, rawdocker.ImagePullOptions{})
	require.NoError(t, err, "pull image %q", ref)

	defer func() { _ = rc.Close() }()

	_, err = io.Copy(io.Discard, rc)
	require.NoError(t, err, "drain image pull stream for %q", ref)
}

// createStoppedContainer creates and starts then stops a container from the shared nginx test
// image, applying extraLabels, and registers t.Cleanup to force-remove it. The returned container
// sits in the "exited" state — a prune candidate unless extraLabels marks it protected.
func createStoppedContainer(
	t *testing.T,
	cli *rawdocker.Client,
	name string,
	extraLabels map[string]string,
) string {
	t.Helper()

	pullTestImage(t, cli, fixtures.NginxReplicatedImage)

	ctx := t.Context()

	resp, err := cli.ContainerCreate(ctx, rawdocker.ContainerCreateOptions{
		Config: &container.Config{Image: fixtures.NginxReplicatedImage, Labels: extraLabels},
		Name:   testenv.ResourceName(cluster.Spec.EnvID, name),
	})
	require.NoError(t, err, "create container %q", name)
	t.Cleanup(func() { forceRemoveContainer(cli, resp.ID) })

	_, err = cli.ContainerStart(ctx, resp.ID, rawdocker.ContainerStartOptions{})
	require.NoError(t, err, "start container %q", name)

	stopTimeout := 1
	_, err = cli.ContainerStop(ctx, resp.ID, rawdocker.ContainerStopOptions{Timeout: &stopTimeout})
	require.NoError(t, err, "stop container %q", name)

	return resp.ID
}

// createDanglingImage commits a throwaway container (never tagged, so the result is dangling —
// exactly what "docker image prune" targets) and registers t.Cleanup to force-remove it. The
// throwaway container writes a few MB into its writable layer before being committed: an
// unmodified commit shares every layer with the still-tagged base image and would let the daemon
// reclaim ~0 bytes on removal, making a real-run SpaceReclaimed>0 assertion flaky.
func createDanglingImage(t *testing.T, cli *rawdocker.Client) string {
	t.Helper()

	pullTestImage(t, cli, fixtures.NginxReplicatedImage)

	ctx := t.Context()

	resp, err := cli.ContainerCreate(ctx, rawdocker.ContainerCreateOptions{
		Config: &container.Config{
			Image: fixtures.NginxReplicatedImage,
			Cmd:   []string{"sh", "-c", "dd if=/dev/zero of=/prune-marker bs=1M count=2"},
		},
		Name: testenv.ResourceName(cluster.Spec.EnvID, "prune-dangling-src"),
	})
	require.NoError(t, err, "create throwaway container for image commit")
	t.Cleanup(func() { forceRemoveContainer(cli, resp.ID) })

	_, err = cli.ContainerStart(ctx, resp.ID, rawdocker.ContainerStartOptions{})
	require.NoError(t, err, "start throwaway container")

	waited := cli.ContainerWait(ctx, resp.ID, rawdocker.ContainerWaitOptions{
		Condition: container.WaitConditionNotRunning,
	})
	select {
	case <-waited.Result:
	case waitErr := <-waited.Error:
		require.NoError(t, waitErr, "wait for throwaway container to write its marker file")
	case <-time.After(30 * time.Second):
		t.Fatal("throwaway container did not exit before writing its marker file")
	}

	commit, err := cli.ContainerCommit(ctx, resp.ID, rawdocker.ContainerCommitOptions{})
	require.NoError(t, err, "commit throwaway container to a dangling image")

	_, err = cli.ContainerRemove(ctx, resp.ID, rawdocker.ContainerRemoveOptions{Force: true})
	require.NoError(t, err, "remove throwaway container after commit")

	t.Cleanup(func() {
		_, _ = cli.ImageRemove(
			context.Background(),
			commit.ID,
			rawdocker.ImageRemoveOptions{Force: true},
		)
	})

	return commit.ID
}

// removeNetworkAtCleanup removes networkID, best effort, when the test ends.
func removeNetworkAtCleanup(t *testing.T, cli *rawdocker.Client, networkID string) {
	t.Helper()

	t.Cleanup(func() {
		_, _ = cli.NetworkRemove(context.Background(), networkID, rawdocker.NetworkRemoveOptions{})
	})
}

// removeVolumeAtCleanup force-removes the volume name, best effort, when the test ends.
func removeVolumeAtCleanup(t *testing.T, cli *rawdocker.Client, name string) {
	t.Helper()

	t.Cleanup(func() {
		_, _ = cli.VolumeRemove(
			context.Background(),
			name,
			rawdocker.VolumeRemoveOptions{Force: true},
		)
	})
}

// removeServiceAtCleanup removes serviceID, best effort, when the test ends.
func removeServiceAtCleanup(t *testing.T, cli *rawdocker.Client, serviceID string) {
	t.Helper()

	t.Cleanup(func() {
		_, _ = cli.ServiceRemove(context.Background(), serviceID, rawdocker.ServiceRemoveOptions{})
	})
}

// removeConfigAtCleanup removes configID, best effort, when the test ends.
func removeConfigAtCleanup(t *testing.T, cli *rawdocker.Client, configID string) {
	t.Helper()

	t.Cleanup(func() {
		_, _ = cli.ConfigRemove(context.Background(), configID, rawdocker.ConfigRemoveOptions{})
	})
}

// removeSecretAtCleanup removes secretID, best effort, when the test ends.
func removeSecretAtCleanup(t *testing.T, cli *rawdocker.Client, secretID string) {
	t.Helper()

	t.Cleanup(func() {
		_, _ = cli.SecretRemove(context.Background(), secretID, rawdocker.SecretRemoveOptions{})
	})
}

// forceRemoveContainer is a cleanup's best-effort removal of containerID, which may already be
// gone.
func forceRemoveContainer(cli *rawdocker.Client, containerID string) {
	_, _ = cli.ContainerRemove(
		context.Background(),
		containerID,
		rawdocker.ContainerRemoveOptions{Force: true},
	)
}

// assertContainerExists inspects containerID and asserts it exists (or has been removed).
func assertContainerExists(
	t *testing.T,
	cli *rawdocker.Client,
	containerID string,
	wantExists bool,
) {
	t.Helper()

	_, err := cli.ContainerInspect(t.Context(), containerID, rawdocker.ContainerInspectOptions{})
	if wantExists {
		assert.NoError(t, err, "container %s must still exist", containerID)
	} else {
		assert.True(
			t,
			errdefs.IsNotFound(err),
			"container %s must have been removed, got err=%v",
			containerID,
			err,
		)
	}
}

// assertImageExists inspects imageID and asserts it exists (or has been removed).
func assertImageExists(t *testing.T, cli *rawdocker.Client, imageID string, wantExists bool) {
	t.Helper()

	_, err := cli.ImageInspect(t.Context(), imageID)
	if wantExists {
		assert.NoError(t, err, "image %s must still exist", imageID)
	} else {
		assert.True(
			t,
			errdefs.IsNotFound(err),
			"image %s must have been removed, got err=%v",
			imageID,
			err,
		)
	}
}

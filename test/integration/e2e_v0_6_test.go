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
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	dockersdk "github.com/docker/docker/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/agent/collector"
	"github.com/leinardi/runhold/internal/agent/composerefresh"
	"github.com/leinardi/runhold/internal/agent/composereport"
	"github.com/leinardi/runhold/internal/agent/dockerhealth"
	"github.com/leinardi/runhold/internal/agent/executor"
	"github.com/leinardi/runhold/internal/agent/logstream"
	"github.com/leinardi/runhold/internal/agent/termsession"
	"github.com/leinardi/runhold/internal/composeauth"
	"github.com/leinardi/runhold/internal/composecli"
	"github.com/leinardi/runhold/internal/composeprobe"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/testenv"
	agentTransport "github.com/leinardi/runhold/internal/transport/agent"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// This file is the v0.6 acceptance case: an operator presses **Refresh digest** on a Compose
// workload and the digest behind an unchanged tag moves, on a real daemon, through a real agent,
// with a real registry in the middle.
//
// Everything below the API is the product's own code path — `internal/api/workloads`,
// `internal/dispatcher`, `internal/agent/composerefresh`, `internal/composecli` — and the pinned
// Compose plugin's own behaviour is established separately in `e2e_v0_6_compose_cli_test.go`. What
// this case adds is that the parts agree: the availability the projection advertises, the command
// the endpoint echoes, the argv the node runs, the postcondition the agent verifies, the audit row
// written under `compose_service`, and the digest the next inventory cycle reports.
//
// Two facts about the harness shape it:
//
//   - The agent runs natively (in-process), not in a container, so the path-identity proof is
//     satisfied trivially and the Compose files are read off the test host's own filesystem.
//   - The DinD nodes serve their daemon over TCP, and a refresh refuses any endpoint it cannot pin
//     a child process to (`unix://` only, by design — §6.5). So the test puts a Unix socket in
//     front of that TCP endpoint. That is not a workaround around the rule: the socket is a real
//     `unix://` endpoint, the child is pinned to it, and every byte reaches the same daemon.

// composeRefreshWait bounds the whole dispatched operation: pull, recreate, and the agent's
// postcondition re-inspection. Generous because it contains a registry pull, but far below the
// agent's own budget — a refresh that needed longer than this would be a regression, not a slow
// machine.
const composeRefreshWait = 4 * time.Minute

// capabilityWait bounds the wait for the agent's Compose answer, which arrives on connect and is
// re-evaluated per heartbeat. Longer than inventoryWait because the first evaluation runs the
// plugin once per configured project, and a cold first invocation is slower than a snapshot.
const capabilityWait = 90 * time.Second

// refreshedImageBase is what the *second* push is built from. A different base image, not a
// retagged copy of the first: pushing identical content under the same tag produces the same
// digest, and the whole assertion is that the digest moved.
const refreshedImageBase = "busybox:1.37"

func TestE2E_V0_6_ComposeDigestRefresh(t *testing.T) {
	requireCluster(t)

	// The agent under test is this process. A containerized test runner would have to prove path
	// identity from its own mounts, which the harness cannot arrange — and skipping is the honest
	// answer, since passing by pretending to be native would skip the proof this milestone rests on.
	if composeprobe.DetectContainerized("/") {
		t.Skip(
			"the test process is containerized; a native agent is required for the path-identity proof",
		)
	}

	plugin, err := composeprobe.RequirePlugin("")
	if err != nil {
		t.Skipf("no Compose plugin on this host: %v", err)
	}

	cli := clusterClient(t)

	// A Unix endpoint for the node's daemon, which is what a refresh may be pinned to.
	dockerHost := "unix://" + unixProxy(t, cluster.Manager.DockerHost)

	// The registry the pull will contact, and the credential the agent must hold for it. The
	// registry authenticates, so this also establishes that the operator's own DOCKER_CONFIG is
	// what carries the refresh through — nothing is copied anywhere.
	startPrivateRegistry(t, cli)
	pullTestImage(t, cli, composeAppImage)
	pullTestImage(t, cli, refreshedImageBase)

	reference := registryHost + "/" + testenv.ResourceName(cluster.Spec.EnvID, "refresh") + ":1"
	pushAs(t, cli, composeAppImage, reference)

	dockerConfig := writeDockerConfig(t)

	project := testenv.ResourceName(cluster.Spec.EnvID, "refresh")
	workdir := writeComposeProject(t, reference)

	projects := map[string]config.ComposeProjectConfig{
		project: {
			ProjectName: project,
			WorkingDir:  workdir,
			ConfigFiles: []string{"compose.yaml"},
		},
	}

	// The project is brought up by the plugin directly: what is under test is the *refresh*, and a
	// deployment Runhold performed itself would be a weaker starting point than one it merely found.
	runCompose(t, plugin, project, workdir, dockerHost, dockerConfig,
		"up", "--detach", "--pull", "always", "--no-build")

	t.Cleanup(func() {
		runComposeAllowFailure(t, plugin, project, workdir, dockerHost, dockerConfig,
			"down", "--volumes", "--remove-orphans", "--timeout", "1")
	})

	fix := newController(t, testBootstrapToken)
	agentID, rawToken := fix.enroll(t, testBootstrapToken, cluster.Manager.Name)
	launchComposeAgent(t, fix.baseURL, agentID, rawToken, dockerHost, projects, dockerConfig)

	// --- the projection offers the refresh, and says what it would run -------------------------
	var target composeWorkloadJSON

	found := poll(t, capabilityWait, func() bool {
		var list composeWorkloadListJSON

		fix.get(t, "/api/workloads?limit=200", &list)

		for _, item := range list.Items {
			if item.Type == "compose" && item.Project != nil && *item.Project == project {
				target = item

				return item.RefreshBlockedReason == nil && len(item.RefreshCommand) > 0
			}
		}

		return false
	})
	require.Truef(t, found,
		"the Compose workload must be offered a refresh within %s; last refused with: %s",
		capabilityWait, reasonText(target.RefreshBlockedReason))

	require.NotEmpty(t, target.ImageDigest, "the engine must report the digest the instance runs")
	assert.Equal(t, reference, target.ImageRef)
	assert.Contains(t, target.RefreshCommand, plugin,
		"the advertised command must name the plugin the node resolved")
	assert.Contains(t, target.RefreshCommand, "--pull",
		"the advertised command must be the pinned refresh argv")

	oldDigest := target.ImageDigest

	// --- the registry now serves something else behind the same tag ----------------------------
	pushOver(t, cli, refreshedImageBase, reference, composeAppImage)

	// --- the dispatched refresh -----------------------------------------------------------------
	var accepted struct {
		OperationID string   `json:"operationId"`
		Status      string   `json:"status"`
		Command     []string `json:"command"`
	}

	status, body := fix.request(t, http.MethodPost,
		"/api/workloads/"+target.ID+"/refresh-digest", nil)
	require.Equalf(t, http.StatusAccepted, status,
		"the refresh was refused: %s", string(body))
	require.NoError(t, json.Unmarshal(body, &accepted))

	require.NotEmpty(t, accepted.OperationID)
	assert.Equal(t, "accepted", accepted.Status)

	// The response is the record of what was authorized, so it must be the command the operator was
	// shown — not a second rendering that could describe a different operation.
	assert.Equal(t, target.RefreshCommand, accepted.Command,
		"the accepted command must be the one the workload advertised")

	// --- the outcome is recorded under the Compose target ---------------------------------------
	var auditRow map[string]any

	settled := poll(t, composeRefreshWait, func() bool {
		auditRow = map[string]any{}
		if fix.get(t, "/api/audit/"+accepted.OperationID, &auditRow) != http.StatusOK {
			return false
		}

		return auditRow["result"] != nil && auditRow["result"] != "pending"
	})
	require.Truef(t, settled, "the refresh must settle within %s", composeRefreshWait)

	require.Equalf(t, "success", auditRow["result"],
		"the refresh did not succeed; the audit row says: %v", auditRow)
	assert.Equal(t, "compose_service", auditRow["targetType"],
		"a Compose refresh is audited against its own target type")
	assert.Equal(t, target.ID, auditRow["targetId"])

	// --- the digest moved, and nothing else did -------------------------------------------------
	var after composeWorkloadJSON

	moved := poll(t, composeRefreshWait, func() bool {
		var list composeWorkloadListJSON

		fix.get(t, "/api/workloads?limit=200", &list)

		for _, item := range list.Items {
			if item.ID == target.ID {
				after = item

				return item.ImageDigest != "" && item.ImageDigest != oldDigest
			}
		}

		return false
	})
	require.Truef(t, moved,
		"the running digest must move off %s within %s (still %s)",
		oldDigest, composeRefreshWait, after.ImageDigest)

	// The reference is what makes this a *digest* refresh: a refresh that changed the tag would be
	// a deployment, and the IaC invariant forbids it.
	assert.Equal(t, reference, after.ImageRef, "the image reference must be unchanged")
	assert.Equal(t, target.ReplicasRunning, after.ReplicasRunning,
		"the instance count must be unchanged")
	assert.Equal(t, "uniform", after.ImageState,
		"every instance must run the one refreshed image")

	// And the declaration itself is untouched — Runhold reconciles through the operator's files and
	// never edits them.
	declared, readErr := os.ReadFile(filepath.Join(workdir, "compose.yaml"))
	require.NoError(t, readErr, "read the project's Compose file back")
	assert.Equal(t, composeProjectFile(reference), string(declared),
		"the Compose file must be byte-identical after a refresh")
}

// TestE2E_V0_6_ComposeRefreshRefusesAnUnconfiguredProject establishes the identity gate from the
// outside: an explicit `compose_projects` entry is the only thing that makes a project refreshable,
// and Compose's own labels corroborate rather than authorize (roadmap §16.6).
//
// It is the same running project as above, with the agent told nothing about it — so what is being
// measured is the configuration and not the containers.
func TestE2E_V0_6_ComposeRefreshRefusesAnUnconfiguredProject(t *testing.T) {
	requireCluster(t)

	rawCli, err := dockersdk.NewClientWithOpts(
		dockersdk.WithHost(cluster.Manager.DockerHost),
		dockersdk.WithAPIVersionNegotiation(),
	)
	require.NoError(t, err, "create a raw Docker client for the cluster manager")
	t.Cleanup(func() { _ = rawCli.Close() })

	project := testenv.ResourceName(cluster.Spec.EnvID, "unconfigured")

	// A floating tag, so the refusal under test is the one about Compose identity. The image-policy
	// answers come first in the matrix, and a semver-looking tag would refuse this workload for a
	// reason that has nothing to do with whether the project is configured. Tagged locally rather
	// than pulled, since the image itself is irrelevant — only the shape of its reference matters.
	floating := testenv.ResourceName(cluster.Spec.EnvID, "unconfigured") + ":latest"

	pullTestImage(t, rawCli, composeAppImage)

	tagCtx, cancelTag := opCtx(registryWait)
	defer cancelTag()

	require.NoError(t, rawCli.ImageTag(tagCtx, composeAppImage, floating),
		"tag the fixture image under a floating reference")

	createComposeContainer(t, rawCli,
		testenv.ResourceName(cluster.Spec.EnvID, "unconfigured-web-1"), project, "web", floating)

	fix := newController(t, testBootstrapToken)
	agentID, rawToken := fix.enroll(t, testBootstrapToken, cluster.Manager.Name)

	// No compose_projects at all: the agent can say nothing about a project it was never told about.
	launchComposeAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost,
		map[string]config.ComposeProjectConfig{}, "")

	// The wait is for the agent's own answer, not merely for the workload: before its first
	// capability report lands the projection says "not reported yet", which is a different state
	// from "this agent has no such project" and would make the assertion below race the heartbeat.
	const unconfigured = "the agent has no Compose configuration for this project"

	var target composeWorkloadJSON

	found := poll(t, capabilityWait, func() bool {
		var list composeWorkloadListJSON

		fix.get(t, "/api/workloads?limit=200", &list)

		for _, item := range list.Items {
			if item.Type == "compose" && item.Project != nil && *item.Project == project {
				target = item

				return item.RefreshBlockedReason != nil &&
					*item.RefreshBlockedReason == unconfigured
			}
		}

		return false
	})
	require.Truef(t, found,
		"an unconfigured project must be listed and refused within %s; last reason was: %s",
		capabilityWait, reasonText(target.RefreshBlockedReason))

	assert.Empty(t, target.RefreshCommand,
		"a workload with no refresh must advertise no command to run")

	// And the endpoint refuses it with the same sentence the projection carries, so the API and the
	// UI cannot explain one refusal two different ways.
	status, body := fix.request(t, http.MethodPost,
		"/api/workloads/"+target.ID+"/refresh-digest", nil)
	require.Equalf(t, http.StatusConflict, status, "want 409, got %d: %s", status, string(body))

	var errResp struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}

	require.NoError(t, json.Unmarshal(body, &errResp))
	assert.Equal(t, "refresh_blocked", errResp.Code)
	assert.Equal(t, *target.RefreshBlockedReason, errResp.Message)
}

// reasonText renders a refusal for a failure message, distinguishing "no reason recorded" from a
// workload that was never seen at all.
func reasonText(reason *string) string {
	if reason == nil {
		return "(no refusal recorded)"
	}

	return *reason
}

// --- JSON shapes -------------------------------------------------------------------------------

type composeWorkloadJSON struct {
	ID                   string   `json:"id"`
	Type                 string   `json:"type"`
	Name                 string   `json:"name"`
	Project              *string  `json:"project"`
	ImageRef             string   `json:"imageRef"`
	ImageDigest          string   `json:"imageDigest"`
	ImageState           string   `json:"imageState"`
	ReplicasRunning      *int64   `json:"replicasRunning"`
	RefreshCommand       []string `json:"refreshCommand"`
	RefreshBlockedReason *string  `json:"refreshBlockedReason"`
}

type composeWorkloadListJSON struct {
	Items []composeWorkloadJSON `json:"items"`
}

// --- Harness -----------------------------------------------------------------------------------

// unixProxy serves a Unix socket that forwards to the node's TCP daemon endpoint, and returns its
// path.
//
// The DinD provider publishes each node's daemon over TCP, and a Compose refresh refuses any
// endpoint it cannot pin a child process to. The socket is a genuine `unix://` endpoint in front of
// the same daemon — the agent resolves it, the child inherits it, and both reach the node the
// controller inspected.
func unixProxy(t *testing.T, dockerHost string) string {
	t.Helper()

	upstream := strings.TrimPrefix(dockerHost, "tcp://")
	require.NotEqual(
		t,
		dockerHost,
		upstream,
		"the cluster's daemon endpoint is not TCP: %s",
		dockerHost,
	)

	// Not t.TempDir(): a Unix socket path is capped near 108 bytes on Linux, and a temp directory
	// named after a long test path can exceed it.
	dir, err := os.MkdirTemp("", "runhold-sock")
	require.NoError(t, err, "create the socket directory")
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	path := filepath.Join(dir, "docker.sock")

	listener, err := net.Listen("unix", path)
	require.NoError(t, err, "listen on %s", path)

	var (
		wg      sync.WaitGroup
		mutex   sync.Mutex
		closed  bool
		closers []func()
	)

	// Cleanup closes **both** ends of every spliced connection. Closing only the accepted end is not
	// enough: the copy that reads from the daemon would stay blocked on a read that never returns,
	// because an idle stream sends nothing for the closed write to fail on — which is how a
	// teardown becomes a seventeen-minute hang instead of a clean one.
	t.Cleanup(func() {
		_ = listener.Close()

		mutex.Lock()
		closed = true

		for _, closeBoth := range closers {
			closeBoth()
		}

		closers = nil
		mutex.Unlock()
		wg.Wait()
	})

	go func() {
		for {
			down, acceptErr := listener.Accept()
			if acceptErr != nil {
				// The listener was closed by cleanup; every other error would repeat forever.
				return
			}

			up, dialErr := net.Dial("tcp", upstream)
			if dialErr != nil {
				_ = down.Close()

				continue
			}

			closeBoth := func() {
				_ = down.Close()
				_ = up.Close()
			}

			mutex.Lock()

			if closed {
				mutex.Unlock()
				closeBoth()

				return
			}

			closers = append(closers, closeBoth)
			mutex.Unlock()
			wg.Add(1)

			go func() {
				defer wg.Done()
				defer closeBoth()

				splice(down, up)
			}()
		}
	}()

	return path
}

// splice copies bytes both ways until either side ends.
func splice(down, up net.Conn) {
	done := make(chan struct{})

	go func() {
		defer close(done)

		_, _ = io.Copy(up, down)
	}()

	_, _ = io.Copy(down, up)
	<-done
}

// launchComposeAgent runs an agent wired exactly as cmd/agent wires one, including the Compose
// capability reporter and the dispatched-refresh handler.
//
// Duplicating that wiring is the point: the other integration cases run a deliberately reduced
// agent, and one without a Compose reporter would advertise nothing and refuse every refresh — a
// green test about a feature that was never reachable.
func launchComposeAgent(
	t *testing.T,
	controllerURL, agentID, rawToken, dockerHost string,
	projects map[string]config.ComposeProjectConfig,
	dockerConfigDir string,
) {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)

	dockerCli, err := dockerclient.NewWithHost(dockerHost)
	require.NoError(t, err, "agent docker client")
	t.Cleanup(func() { _ = dockerCli.Close() })

	info, err := dockerCli.Info(ctx)
	require.NoError(t, err, "agent docker info")

	hello := &wire.HelloPayload{
		Hostname:        info.Hostname,
		OS:              info.OS,
		Arch:            info.Arch,
		EngineVersion:   info.EngineVersion,
		SwarmRole:       info.SwarmRole,
		DockerAvailable: true,
		// What this agent build says it speaks. Without it the controller reads the default 0 as a
		// pre-v0.6 agent and refuses every Compose refresh with "upgrade the agent" — which is the
		// correct answer to a claim this agent never made, and the wrong one about this build.
		ProtocolVersion: wire.ProtocolVersion,
	}

	probe := dockerhealth.New(dockerCli)
	go probe.Run(ctx)

	// The agent runs natively here, so it has no container to inspect and passes no mount lookup —
	// which is what DetectEnvironment expects of a native agent, and what makes path identity
	// trivially true rather than unproven.
	reporter := composereport.New(&composereport.Options{
		Projects:        projects,
		Run:             composeprobe.ExecRunner,
		Root:            "/",
		DockerConfigDir: dockerConfigDir,
		DockerHost:      dockerCli.DaemonHost(),
	})

	refresher := composerefresh.New(&composerefresh.Options{
		Projects:        projects,
		Run:             composeprobe.ExecRunner,
		Root:            "/",
		DockerConfigDir: dockerConfigDir,
		DockerHost:      dockerCli.DaemonHost(),
		Node: &composecli.Node{
			Observe: func(observeCtx context.Context) (*composecli.Facts, error) {
				return observeNode(observeCtx, dockerCli)
			},
			Health: func(healthCtx context.Context, containerID string) (composecli.Health, error) {
				health, healthErr := dockerCli.InspectContainerHealth(healthCtx, containerID)
				if healthErr != nil {
					return composecli.Health{}, fmt.Errorf(
						"inspect container health: %w",
						healthErr,
					)
				}

				return composecli.Health{
					Configured: health.Configured,
					Status:     health.Status,
					Running:    health.Running,
				}, nil
			},
		},
	})

	coll := collector.New(dockerCli, probe)
	exec := executor.New(dockerCli, coll.TriggerRefresh).WithComposeRefresh(refresher.Handle)

	client := agentTransport.New(
		controllerURL,
		agentID,
		rawToken,
		hello,
		probe,
		coll,
		exec,
		logstream.New(dockerCli),
		termsession.New(dockerCli),
		nil,
	).WithComposeCapability(reporter.Build).
		WithComposeDeclarations(reporter.Declarations)

	go client.Run(ctx)
}

// observeNode is one look at the node, read the way cmd/agent reads it.
func observeNode(
	ctx context.Context,
	dockerCli *dockerclient.Client,
) (*composecli.Facts, error) {
	containers, err := dockerCli.ListContainers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}

	networks, err := dockerCli.ListNetworks(ctx)
	if err != nil {
		return nil, fmt.Errorf("list networks: %w", err)
	}

	volumes, err := dockerCli.ListVolumes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list volumes: %w", err)
	}

	return &composecli.Facts{Containers: containers, Networks: networks, Volumes: volumes}, nil
}

// --- Project and registry fixtures -------------------------------------------------------------

// composeProjectFile is the project's declaration. Deliberately minimal: no bind mounts, because
// the daemon that would resolve them runs on the DinD node while the files live on the test host,
// and no build, because a refresh must never be answered by a local build.
func composeProjectFile(reference string) string {
	return fmt.Sprintf(`services:
  web:
    image: %s
    command: ["sleep", "600"]
`, reference)
}

func writeComposeProject(t *testing.T, reference string) string {
	t.Helper()

	dir, err := os.MkdirTemp("", "runhold-compose")
	require.NoError(t, err, "create the project directory")
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	err = os.WriteFile(filepath.Join(dir, "compose.yaml"),
		[]byte(composeProjectFile(reference)), 0o600)
	require.NoError(t, err, "write the project's Compose file")

	return dir
}

// writeDockerConfig is the operator's DOCKER_CONFIG directory: an auths-only config naming the one
// registry this project pulls from. Exactly what the agent validates and hands over untouched.
func writeDockerConfig(t *testing.T) string {
	t.Helper()

	dir, err := os.MkdirTemp("", "runhold-dockercfg")
	require.NoError(t, err, "create the Docker config directory")
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	err = os.WriteFile(filepath.Join(dir, composeauth.ConfigFileName),
		[]byte(inlineAuthConfig(t)), 0o600)
	require.NoError(t, err, "write the Docker config")

	return dir
}

// pushAs tags a local image into the private registry under reference and pushes it, then forgets
// the local tag so a later `--pull always` has to reach the registry.
func pushAs(t *testing.T, cli *dockersdk.Client, base, reference string) {
	t.Helper()

	ctx, cancel := opCtx(registryWait)
	defer cancel()

	require.NoErrorf(t, cli.ImageTag(ctx, base, reference), "tag %s as %s", base, reference)

	pushPrivateImage(t, cli, reference)

	removeImageIfPresent(t, cli, reference)
}

// pushOver publishes a *different* image behind a tag some container already runs, and then points
// the node's local tag back at the image that container was created from.
//
// The restore is not cosmetic. Tagging is a local pointer, so retagging the reference would leave
// the running container's own reference resolving to an image it is not — and Docker then reports
// that container by image ID rather than by name, which the refresh preflight reads (correctly) as
// an image-reference mismatch and refuses. The registry keeps the pushed image regardless; only the
// local pointer is put back.
func pushOver(t *testing.T, cli *dockersdk.Client, base, reference, restore string) {
	t.Helper()

	ctx, cancel := opCtx(registryWait)
	defer cancel()

	require.NoErrorf(t, cli.ImageTag(ctx, base, reference), "tag %s as %s", base, reference)

	pushPrivateImage(t, cli, reference)

	require.NoErrorf(t, cli.ImageTag(ctx, restore, reference),
		"restore %s to %s", reference, restore)
}

// runCompose invokes the host's Compose plugin against the project, failing the test if it does not
// succeed. Used only to arrange state — the refresh under test is dispatched through Runhold.
func runCompose(
	t *testing.T,
	plugin, project, workdir, dockerHost, dockerConfig string,
	args ...string,
) {
	t.Helper()

	out, err := composeCommand(t, plugin, project, workdir, dockerHost, dockerConfig, args...)
	require.NoErrorf(t, err, "compose %v failed: %s", args, out)
}

// runComposeAllowFailure is runCompose for teardown, where a fatal assertion would skip every
// cleanup still queued and leave the project's containers behind.
func runComposeAllowFailure(
	t *testing.T,
	plugin, project, workdir, dockerHost, dockerConfig string,
	args ...string,
) {
	t.Helper()

	out, err := composeCommand(t, plugin, project, workdir, dockerHost, dockerConfig, args...)
	if err != nil {
		t.Logf("compose %v during teardown: %v: %s", args, err, out)
	}
}

func composeCommand(
	t *testing.T,
	plugin, project, workdir, dockerHost, dockerConfig string,
	args ...string,
) (string, error) {
	t.Helper()

	ctx, cancel := opCtx(composeWait)
	defer cancel()

	argv := append([]string{
		"--project-name", project,
		"--project-directory", workdir,
		"--file", filepath.Join(workdir, "compose.yaml"),
	}, args...)

	cmd := exec.CommandContext(ctx, plugin, argv...)
	cmd.Dir = workdir
	cmd.Env = []string{"DOCKER_HOST=" + dockerHost, "PATH=" + os.Getenv("PATH")}

	if dockerConfig != "" {
		cmd.Env = append(cmd.Env, "DOCKER_CONFIG="+dockerConfig)
	}

	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("run compose: %w", err)
	}

	return string(out), nil
}

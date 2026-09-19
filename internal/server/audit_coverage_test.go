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

package server_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/composecli"
	"github.com/leinardi/runhold/internal/composelabels"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/transport/wire"
	"github.com/leinardi/runhold/internal/workloadid"
)

const (
	auditTestServiceID   = "svc-audit-coverage"
	auditTestContainerID = "cont-audit-coverage"
	auditTestNodeID      = "node-audit-coverage"
	auditTestNetworkID   = "net-audit-coverage"
	auditTestVolumeName  = "vol-audit-coverage"
	auditTestConfigID    = "cfg-audit-coverage"
	auditTestSecretID    = "sec-audit-coverage"

	// The Compose workload the digest-refresh case acts on: a project this agent reports it can
	// refresh, and one running container labeled into it.
	auditTestComposeProject   = "audit-compose"
	auditTestComposeService   = "web"
	auditTestComposeContainer = "cont-audit-compose"

	// Distinct from testBootstrapToken so newLiveServer/enrollTestAgent see more
	// than one token value across the package (keeps unparam satisfied).
	auditBootstrapToken = "audit-bootstrap-token"
)

// auditCoverageCases maps every mutating API route to the audit action it must
// record. TestMutatingSpecRoutesAreCovered fails when api/openapi.yaml gains a
// mutating route that is missing here — extend this table when adding actions
// (see the mutating-action skill).
var auditCoverageCases = []struct {
	name       string
	method     string
	path       string
	specRoute  string
	wantAction string
	// wantTargetType is the audit target type the action must be recorded under. Migration 030
	// widened the CHECK to accept the v0.6 kinds, so a handler recording the wrong one now writes
	// a legal row that says the wrong thing — which is worse than the constraint violation it
	// would have been before.
	wantTargetType audit.TargetType
	// agentScoped appends the enrolled agent's ID to path, for the one endpoint whose target is
	// identified by (name, agent) rather than by a globally unique Docker ID.
	agentScoped bool
	// wantOutcome is the structured outcome the row must carry, asserted through the API so it is
	// proven to survive ParseOutcome — which omits anything it cannot name, silently. Left nil for
	// an action whose name is the whole phrase.
	wantOutcome *audit.LifecycleOutcome
	// wantDigestChange is the same assertion for the refresh actions, whose outcome is the digest
	// arm rather than the lifecycle one.
	wantDigestChange audit.DigestChange
	// verify overrides the generic 202+operationId assertion below for routes whose response
	// shape or timing doesn't fit it (e.g. the async maintenance job trigger). When set, the
	// generic block is skipped entirely and this func is run instead.
	verify func(t *testing.T, ctx context.Context, testSrvURL string, queries *db.Queries)
}{
	{
		name:           "container restart",
		method:         http.MethodPost,
		path:           "/api/containers/" + auditTestContainerID + "/restart",
		specRoute:      "POST /api/containers/{containerId}/restart",
		wantAction:     string(wire.ActionContainerRestart),
		wantTargetType: audit.TargetContainer,
		wantOutcome: &audit.LifecycleOutcome{
			Op:         audit.LifecycleRestart,
			ObjectKind: audit.TargetContainer,
			PriorState: audit.PriorRunning,
		},
	},
	{
		name:           "container stop",
		method:         http.MethodPost,
		path:           "/api/containers/" + auditTestContainerID + "/stop",
		specRoute:      "POST /api/containers/{containerId}/stop",
		wantAction:     string(wire.ActionContainerStop),
		wantTargetType: audit.TargetContainer,
		wantOutcome: &audit.LifecycleOutcome{
			Op:         audit.LifecycleStop,
			ObjectKind: audit.TargetContainer,
			PriorState: audit.PriorRunning,
		},
	},
	{
		// Placed before the container-remove case: that one deletes the container this session
		// is opened against, and a terminal session needs its container to still exist.
		name:           "terminal session end",
		method:         http.MethodDelete,
		path:           "/api/terminal/sessions/placeholder",
		specRoute:      "DELETE /api/terminal/sessions/{sessionId}",
		wantAction:     "terminal.end_requested",
		wantTargetType: audit.TargetContainer,
		verify:         verifyTerminalEndRequestedAudit,
	},
	{
		name:           "container remove",
		method:         http.MethodDelete,
		path:           "/api/containers/" + auditTestContainerID,
		specRoute:      "DELETE /api/containers/{containerId}",
		wantAction:     string(wire.ActionContainerRemove),
		wantTargetType: audit.TargetContainer,
		wantOutcome: &audit.LifecycleOutcome{
			Op:         audit.LifecycleRemove,
			ObjectKind: audit.TargetContainer,
			PriorState: audit.PriorRunning,
		},
	},
	{
		name:           "service restart",
		method:         http.MethodPost,
		path:           "/api/services/" + auditTestServiceID + "/restart",
		specRoute:      "POST /api/services/{serviceId}/restart",
		wantAction:     string(wire.ActionServiceRestart),
		wantTargetType: audit.TargetService,
		wantOutcome: &audit.LifecycleOutcome{
			Op:         audit.LifecycleRestart,
			ObjectKind: audit.TargetService,
			Mode:       audit.ModeRolling,
		},
	},
	{
		name:             "service refresh digest",
		method:           http.MethodPost,
		path:             "/api/services/" + auditTestServiceID + "/refresh-digest",
		specRoute:        "POST /api/services/{serviceId}/refresh-digest",
		wantAction:       string(wire.ActionServiceDigestRefresh),
		wantTargetType:   audit.TargetService,
		wantDigestChange: audit.DigestRefreshed,
	},
	{
		name:           "service remove",
		method:         http.MethodDelete,
		path:           "/api/services/" + auditTestServiceID,
		specRoute:      "DELETE /api/services/{serviceId}",
		wantAction:     string(wire.ActionServiceRemove),
		wantTargetType: audit.TargetService,
		wantOutcome: &audit.LifecycleOutcome{
			Op:         audit.LifecycleRemove,
			ObjectKind: audit.TargetService,
		},
	},
	{
		name:       "node prune plan",
		method:     http.MethodPost,
		path:       "/api/nodes/" + auditTestNodeID + "/prune/plan",
		specRoute:  "POST /api/nodes/{nodeId}/prune/plan",
		wantAction: string(wire.ActionNodePrune),
		verify:     verifyNodePrunePlanAudit,
	},
	{
		name:       "node prune run",
		method:     http.MethodPost,
		path:       "/api/nodes/" + auditTestNodeID + "/prune",
		specRoute:  "POST /api/nodes/{nodeId}/prune",
		wantAction: "job.run",
		verify:     verifyNodePruneRunAudit,
	},
	{
		name:           "network remove",
		method:         http.MethodDelete,
		path:           "/api/networks/" + auditTestNetworkID,
		specRoute:      "DELETE /api/networks/{networkId}",
		wantAction:     string(wire.ActionNetworkRemove),
		wantTargetType: audit.TargetNetwork,
		wantOutcome: &audit.LifecycleOutcome{
			Op:         audit.LifecycleRemove,
			ObjectKind: audit.TargetNetwork,
		},
	},
	{
		// agentId is required: a volume name means nothing without the node it lives on.
		name:           "volume remove",
		method:         http.MethodDelete,
		path:           "/api/volumes/" + auditTestVolumeName + "?agentId=",
		specRoute:      "DELETE /api/volumes/{volumeName}",
		wantAction:     string(wire.ActionVolumeRemove),
		wantTargetType: audit.TargetVolume,
		wantOutcome: &audit.LifecycleOutcome{
			Op:         audit.LifecycleRemove,
			ObjectKind: audit.TargetVolume,
		},
		agentScoped: true,
	},
	{
		name:           "config remove",
		method:         http.MethodDelete,
		path:           "/api/configs/" + auditTestConfigID,
		specRoute:      "DELETE /api/configs/{configId}",
		wantAction:     string(wire.ActionConfigRemove),
		wantTargetType: audit.TargetConfig,
		wantOutcome: &audit.LifecycleOutcome{
			Op:         audit.LifecycleRemove,
			ObjectKind: audit.TargetConfig,
		},
	},
	{
		name:           "secret remove",
		method:         http.MethodDelete,
		path:           "/api/secrets/" + auditTestSecretID,
		specRoute:      "DELETE /api/secrets/{secretId}",
		wantAction:     string(wire.ActionSecretRemove),
		wantTargetType: audit.TargetSecret,
		wantOutcome: &audit.LifecycleOutcome{
			Op:         audit.LifecycleRemove,
			ObjectKind: audit.TargetSecret,
		},
	},
	{
		name:       "agent revoke",
		method:     http.MethodPost,
		path:       "/api/agents/" + auditTestRevokedAgentID + "/revoke",
		specRoute:  "POST /api/agents/{agentId}/revoke",
		wantAction: "agent.revoke",
		verify:     verifyAgentRevokeAudit,
	},
	{
		name:       "quarantine acknowledge",
		method:     http.MethodPost,
		path:       "/api/quarantines/container/" + auditTestQuarantineID + "/acknowledge",
		specRoute:  "POST /api/quarantines/{targetType}/{targetId}/acknowledge",
		wantAction: "quarantine.acknowledge",
		verify:     verifyQuarantineAcknowledgeAudit,
	},
	{
		name:           "compose workload refresh digest",
		method:         http.MethodPost,
		path:           "/api/workloads/compose/refresh-digest",
		specRoute:      "POST /api/workloads/{workloadId}/refresh-digest",
		wantAction:     string(wire.ActionComposeDigestRefresh),
		wantTargetType: audit.TargetComposeService,
		verify:         verifyComposeRefreshAudit,
	},
	{
		// Must run last: relies on the container/service remove cases above having already
		// deleted the seeded inventory, so the digest-refresh job discovers zero targets and
		// its async run completes almost immediately.
		name:       "maintenance job run",
		method:     http.MethodPost,
		path:       "/api/jobs/digest-refresh/run",
		specRoute:  "POST /api/jobs/{jobName}/run",
		wantAction: "job.run",
		verify:     verifyMaintenanceJobRunAudit,
	},
}

// auditExemptSpecRoutes are POST/DELETE spec routes that are not runtime
// mutations of Docker state: enrollment, log-stream lifecycle, debug.
var auditExemptSpecRoutes = map[string]struct{}{
	"POST /api/agents/enroll":                 {},
	"POST /api/containers/{containerId}/logs": {},
	"POST /api/services/{serviceId}/logs":     {},
	// The agent's own log output: a read-only stream, like the two above.
	"POST /api/agents/{agentId}/logs": {},
	"DELETE /api/streams/{streamId}":  {},
	// Renewing a stream's lease is bookkeeping on a read-only stream.
	"POST /api/streams/{streamId}/keepalive": {},
	// Issuing a WebSocket ticket is in-memory bookkeeping that authorizes one later upgrade;
	// nothing changes until the upgrade, whose own actions are audited.
	"POST /api/stream/tickets": {},
	// Image-check endpoints query the remote registry; they do not mutate Docker state.
	"POST /api/images/check":               {},
	"POST /api/services/{serviceId}/check": {},
}

// startFakeAgentResponder answers every action.request envelope with a success
// action.result, echoing the envelope ID (the hub correlates by envelope ID).
// It stops on context cancellation or any read/write error.
func startFakeAgentResponder(ctx context.Context, conn *websocket.Conn) {
	startRecordingAgentResponder(ctx, conn, nil)
}

// startRecordingAgentResponder is startFakeAgentResponder that also reports what it was asked to
// do, for tests asserting on which agent received an action rather than on its outcome. A nil
// channel records nothing; a full one drops rather than blocking the responder.
func startRecordingAgentResponder(
	ctx context.Context,
	conn *websocket.Conn,
	received chan<- wire.ActionRequestPayload,
) {
	go func() {
		for {
			var env wire.Envelope

			readErr := wsjson.Read(ctx, conn, &env)
			if readErr != nil {
				return
			}

			if env.Type != wire.TypeActionRequest {
				continue
			}

			var req wire.ActionRequestPayload

			unmarshalErr := json.Unmarshal(env.Payload, &req)
			if unmarshalErr != nil {
				return
			}

			if received != nil {
				select {
				case received <- req:
				default:
				}
			}

			result := wire.ActionResultPayload{
				OperationID: req.OperationID,
				Status:      wire.ActionStatusSuccess,
			}

			if req.Action == wire.ActionComposeDigestRefresh {
				// A bare success carries nothing to build a phrase from. A real agent answers a
				// Compose refresh with what it observed afterwards, and the audited outcome is
				// derived from exactly this, so the fake has to speak the same way.
				result.ComposeRefresh = &wire.ComposeRefreshResult{
					Version:       wire.ComposeRefreshResultVersion,
					Determination: string(composecli.DeterminationRefreshed),
					Digest:        auditTestLandedDigest,
					Instances: []wire.ComposeInstanceResult{
						{Number: 1, Refreshed: true, Settled: true},
					},
				}
			}

			payload, marshalErr := json.Marshal(result)
			if marshalErr != nil {
				return
			}

			reply := wire.Envelope{
				Type:    wire.TypeActionResult,
				ID:      env.ID,
				TS:      time.Now().UTC(),
				Payload: payload,
			}

			writeErr := wsjson.Write(ctx, conn, reply)
			if writeErr != nil {
				return
			}
		}
	}()
}

// seedComposeCapability makes the agent say it can refresh the seeded Compose project.
//
// Capability is the agent's own statement about itself, and the controller refuses a refresh
// without it — so a test that skipped this would be testing the refusal, not the dispatch.
func seedComposeCapability(
	t *testing.T,
	ctx context.Context,
	testSrvURL string,
	conn *websocket.Conn,
) {
	t.Helper()

	sendTestMessage(t, ctx, conn, wire.TypeHeartbeat, wire.HeartbeatPayload{
		DockerAvailable: true,
		Report: wire.AgentReport{
			Version: wire.AgentReportVersion,
			// Repeated from Hello: a heartbeat's report is what the node binding is re-derived
			// from, so one that omitted it would unbind this agent from the node it is on and take
			// the prune case's dispatch with it.
			SelfNodeID: auditTestNodeID,
			Compose: &wire.ComposeCapability{
				Version:             wire.ComposeCapabilityVersion,
				CLIVersion:          "v2.40.0",
				CapabilityComplete:  true,
				CredentialsComplete: true,
				// The registry the seeded image comes from: without a credential for it — or a
				// past check that resolved the image anonymously — the controller refuses the
				// refresh rather than dispatching one the node would fail.
				CredentialHosts: []string{"docker.io"},
				Projects: []wire.ComposeProjectCapability{{
					ProjectName:     auditTestComposeProject,
					RefreshEligible: true,
					Invocation: &wire.ComposeProjectInvocation{
						Plugin:      "/usr/libexec/docker/cli-plugins/docker-compose",
						WorkingDir:  "/srv/compose/audit",
						ConfigFiles: []string{"compose.yaml"},
					},
				}},
			},
		},
	})

	// The declared project model, published the way an agent with a configured project publishes
	// it. Without it the fleet has a Compose container whose project nothing declares, which is
	// exactly the state the consumer projection refuses to call safe — so every removal endpoint in
	// this table would start answering "unknown" instead of acting.
	sendTestMessage(t, ctx, conn, wire.TypeComposeProjectsSnapshot, wire.ComposeProjectsSnapshot{
		Version:     wire.ComposeProjectsSnapshotVersion,
		Generation:  1,
		CollectedAt: time.Now().UTC(),
		Complete:    true,
		Projects: []wire.ComposeProjectDeclarations{{
			Project:  auditTestComposeProject,
			Services: []string{auditTestComposeService},
		}},
	})

	require.Eventually(t, func() bool {
		return apiObjectExists(ctx, testSrvURL, "/api/workloads/"+auditComposeWorkloadID())
	}, waitTimeout, waitPoll)
}

// auditComposeAgentID is the enrolled agent this run's Compose workload belongs to.
//
// A variable because the ID is assigned at enrollment, and a package-level one because the verify
// hook's signature is fixed by the case table. Written once, before any case runs, and read only by
// the Compose case within the same test.
var auditComposeAgentID string

// auditComposeWorkloadID is the seeded Compose workload's identity, built the same way the
// projection builds it — a Compose workload is scoped to its node, so the agent is part of it.
func auditComposeWorkloadID() string {
	return workloadid.Compose(
		auditComposeAgentID, auditTestComposeProject, auditTestComposeService)
}

// verifyComposeRefreshAudit covers the one mutating route whose work outlives its request: a cold
// pull takes minutes, so the response is an acceptance and the audit event lands when the operation
// ends rather than before the response is written.
func verifyComposeRefreshAudit(
	t *testing.T,
	ctx context.Context,
	testSrvURL string,
	_ *db.Queries,
) {
	t.Helper()

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		testSrvURL+"/api/workloads/"+auditComposeWorkloadID()+"/refresh-digest",
		http.NoBody,
	)
	require.NoError(t, err)

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)

	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equalf(t, http.StatusAccepted, resp.StatusCode, "body: %s", body)

	var accepted struct {
		OperationID string   `json:"operationId"`
		Command     []string `json:"command"`
	}

	require.NoError(t, json.Unmarshal(body, &accepted))
	require.NotEmpty(t, accepted.OperationID)

	// The exact command, from the agent's reported invocation through the same argv builder the
	// child process is started with: a preflight that showed anything else would be describing a
	// different operation than the one being authorized.
	require.Equal(t, []string{
		"/usr/libexec/docker/cli-plugins/docker-compose",
		"--project-name", auditTestComposeProject,
		"--project-directory", "/srv/compose/audit",
		"--file", "/srv/compose/audit/compose.yaml",
		"up", "--detach", "--pull", "always", "--no-deps", "--no-build",
		"--scale", auditTestComposeService + "=1", auditTestComposeService,
	}, accepted.Command)

	require.Eventually(t, func() bool {
		return composeRefreshAuditRecorded(ctx, testSrvURL)
	}, waitTimeout, waitPoll)
}

// composeRefreshAuditRecorded reports whether the dispatched refresh has been audited under the
// Compose target type.
func composeRefreshAuditRecorded(ctx context.Context, testSrvURL string) bool {
	auditResp, err := doGet(ctx, testSrvURL,
		"/api/audit?target_id="+auditComposeWorkloadID()+
			"&action="+string(wire.ActionComposeDigestRefresh))
	if err != nil {
		return false
	}

	defer auditResp.Body.Close()

	var list struct {
		Events []struct {
			TargetType string `json:"targetType"`
			TargetName string `json:"targetName"`
			Outcome    *struct {
				Kind   string               `json:"kind"`
				Digest *audit.DigestOutcome `json:"digest"`
			} `json:"outcome"`
		} `json:"events"`
	}

	if json.NewDecoder(auditResp.Body).Decode(&list) != nil {
		return false
	}

	if len(list.Events) != 1 {
		return false
	}

	event := list.Events[0]
	if event.TargetType != string(audit.TargetComposeService) ||
		event.TargetName != auditTestComposeProject+"/"+auditTestComposeService {
		return false
	}

	// Built by ComposeOutcomeOf from the agent's own answer, not from what the controller asked
	// for: the digest recorded is the one seen afterwards.
	return event.Outcome != nil && event.Outcome.Digest != nil &&
		event.Outcome.Digest.Change == audit.DigestRefreshed &&
		event.Outcome.Digest.To == auditTestLandedDigest &&
		event.Outcome.Digest.Instances != nil &&
		event.Outcome.Digest.Instances.Total == 1 &&
		event.Outcome.Digest.Instances.Refreshed == 1
}

// seedAuditInventory pushes one service and one container owned by the test
// agent and waits until both are visible through the API.
func seedAuditInventory(
	t *testing.T,
	ctx context.Context,
	testSrvURL string,
	conn *websocket.Conn,
) {
	t.Helper()

	collectedAt := time.Now().UTC().Format(time.RFC3339)

	snapshot := wire.InventorySnapshotPayload{
		Kinds: []wire.InventoryKind{
			wire.KindNode,
			wire.KindService,
			wire.KindContainer,
			wire.KindNetwork,
			wire.KindVolume,
			wire.KindConfig,
			wire.KindSecret,
		},
		// Every kind is reported as fully collected, so the consumer projection has the coverage it
		// needs to answer "safe" rather than "unknown" — which is what the removal endpoints
		// require, and what they must refuse without.
		Completeness: map[wire.InventoryKind]bool{
			wire.KindNode:      true,
			wire.KindService:   true,
			wire.KindContainer: true,
			wire.KindNetwork:   true,
			wire.KindVolume:    true,
			wire.KindConfig:    true,
			wire.KindSecret:    true,
		},
		CollectedAt: collectedAt,
		IsLeader:    true,
		Nodes: []wire.NodeRecord{
			{
				NodeID:        auditTestNodeID,
				Hostname:      "audit-host",
				Role:          "manager",
				Availability:  "active",
				Status:        "ready",
				EngineVersion: testEngineVersion,
				OS:            "linux",
				Arch:          "amd64",
			},
		},
		Services: []wire.ServiceRecord{
			{
				ServiceID:   auditTestServiceID,
				Name:        "audit-coverage-svc",
				Mode:        "replicated",
				ImageRef:    "nginx:1",
				CollectedAt: collectedAt,
			},
		},
		Containers: []wire.ContainerRecord{
			{
				ContainerID: auditTestContainerID,
				Name:        "audit-coverage-cont",
				ImageRef:    "nginx:1",
				Status:      "running",
				CollectedAt: collectedAt,
			},
			{
				// The Compose workload's one instance. Its platform is reported because the
				// dispatch binding names one, and a controller that could not tie the image check
				// to what is running refuses rather than guessing.
				ContainerID:    auditTestComposeContainer,
				Name:           "audit-compose-web-1",
				ImageRef:       "nginx:1",
				ImageDigest:    "nginx@sha256:" + strings.Repeat("a", 64),
				Status:         "running",
				PlatformOS:     "linux",
				PlatformArch:   "amd64",
				ComposeProject: auditTestComposeProject,
				ComposeService: auditTestComposeService,
				// Empty rather than omitted: an agent that reports the consumer evidence block
				// always sends both lists, and their presence is what tells the receiver the
				// platform strings beside them are reported rather than unknown.
				Networks: []wire.ObjectRef{},
				Mounts:   []wire.MountRef{},
				Labels: map[string]string{
					composelabels.Project:         auditTestComposeProject,
					composelabels.Service:         auditTestComposeService,
					composelabels.ContainerNumber: "1",
				},
				CollectedAt: collectedAt,
			},
		},
		// Unused, and of the kinds Runhold supports removing: a bridge network at local scope and a
		// local-driver volume. Anything else would be refused by the removal allowlist before the
		// audit question this test asks could even arise.
		Networks: []wire.NetworkRecord{
			{
				NetworkID:   auditTestNetworkID,
				Name:        "audit-coverage-net",
				Driver:      "bridge",
				Scope:       "local",
				CollectedAt: collectedAt,
			},
		},
		Volumes: []wire.VolumeRecord{
			{
				VolumeName:  auditTestVolumeName,
				Driver:      "local",
				Scope:       "local",
				CollectedAt: collectedAt,
			},
		},
		Configs: []wire.ConfigRecord{
			{
				ConfigID:    auditTestConfigID,
				Name:        "audit-coverage-cfg",
				CollectedAt: collectedAt,
			},
		},
		Secrets: []wire.SecretRecord{
			{
				SecretID:    auditTestSecretID,
				Name:        "audit-coverage-sec",
				CollectedAt: collectedAt,
			},
		},
	}

	sendTestMessage(t, ctx, conn, wire.TypeInventorySnapshot, snapshot)

	// Sent twice: cluster-wide authority is only confirmed after consecutive leader claims from
	// one session (hub.clusterAuthorityConfirmThreshold), and configs and secrets are cluster-wide
	// kinds whose coverage — and whose removal routing — depends on a confirmed manager.
	sendTestMessage(t, ctx, conn, wire.TypeInventorySnapshot, snapshot)

	require.Eventually(t, func() bool {
		return apiObjectExists(ctx, testSrvURL, "/api/services/"+auditTestServiceID) &&
			apiObjectExists(ctx, testSrvURL, "/api/containers/"+auditTestContainerID) &&
			apiObjectExists(ctx, testSrvURL, "/api/nodes/"+auditTestNodeID) &&
			apiObjectExists(ctx, testSrvURL, "/api/networks/"+auditTestNetworkID) &&
			apiObjectExists(ctx, testSrvURL, "/api/configs/"+auditTestConfigID) &&
			apiObjectExists(ctx, testSrvURL, "/api/secrets/"+auditTestSecretID)
	}, waitTimeout, waitPoll)
}

// verifyNodePrunePlanAudit exercises the node-scoped prune plan preview separately from the
// generic driver above: its response is a single TargetResult (200 OK), not the generic
// 202+operationId shape — the underlying node.prune dispatch is still audited automatically
// (dispatcher.Run), so this polls /api/audit the same way verifyMaintenanceJobRunAudit does.
// auditTestLandedDigest is the digest the fake agent reports a Compose refresh landed on. Of the
// stored shape, because an outcome carrying anything else is dropped on write.
const auditTestLandedDigest = "sha256:" +
	"2222222222222222222222222222222222222222222222222222222222222222"

// auditTestRevokedAgentID is the agent the revocation case seeds and revokes. A row of its own,
// never the fixture's connected agent: the cases after this one still need that session.
const auditTestRevokedAgentID = "agent-revoked-fixture"

// verifyAgentRevokeAudit revokes a seeded agent through the admin endpoint and asserts both that
// the credential is gone and that withdrawing it was audited.
func verifyAgentRevokeAudit(
	t *testing.T,
	ctx context.Context,
	testSrvURL string,
	queries *db.Queries,
) {
	t.Helper()

	require.NoError(t, queries.InsertAgent(ctx, &db.InsertAgentParams{
		AgentID:       auditTestRevokedAgentID,
		TokenHash:     "not-a-real-hash",
		Hostname:      "revoke-fixture-host",
		DisplayName:   "revoke-fixture-host",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: testEngineVersion,
		SwarmRole:     "worker",
		EnrolledAt:    time.Now().UTC(),
	}), "seed agent")

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		testSrvURL+"/api/agents/"+auditTestRevokedAgentID+"/revoke",
		http.NoBody,
	)
	require.NoError(t, err)

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)

	defer resp.Body.Close()

	require.Equal(t, http.StatusNoContent, resp.StatusCode)

	agentRec, err := queries.GetAgentByID(ctx, auditTestRevokedAgentID)
	require.NoError(t, err)
	require.True(t, agentRec.RevokedAt.Valid, "revocation must stamp revoked_at")
	require.NotEqual(t, "not-a-real-hash", agentRec.TokenHash, "the old hash must be unusable")

	require.Eventually(t, func() bool {
		auditResp, getErr := doGet(
			ctx, testSrvURL,
			"/api/audit?target_id="+auditTestRevokedAgentID+"&action=agent.revoke",
		)
		if getErr != nil {
			return false
		}

		defer auditResp.Body.Close()

		var body struct {
			Events []struct {
				Action string `json:"action"`
				Result string `json:"result"`
			} `json:"events"`
		}

		if json.NewDecoder(auditResp.Body).Decode(&body) != nil {
			return false
		}

		return len(body.Events) == 1 && body.Events[0].Result == string(audit.ResultSuccess)
	}, waitTimeout, waitPoll, "the revocation must be audited")
}

// auditTestQuarantineID is the target the quarantine-acknowledgement case seeds and clears.
const auditTestQuarantineID = "ctr-quarantined-fixture"

// verifyQuarantineAcknowledgeAudit seeds a quarantine, acknowledges it through the admin endpoint,
// and asserts both that the block is gone and that clearing it was audited.
//
// The quarantine is seeded directly rather than driven through a real indeterminate outcome: no
// shipped endpoint sets QuarantineOnIndeterminate yet (Phase 6's Compose refresh is the first), and
// this case exists to prove the acknowledgement is audited, not to re-test how quarantines arise —
// internal/dispatcher covers that.
func verifyQuarantineAcknowledgeAudit(
	t *testing.T,
	ctx context.Context,
	testSrvURL string,
	queries *db.Queries,
) {
	t.Helper()

	// A quarantine only ever exists alongside the audit event that created it, so seed it the way
	// production does: acquire the intent, then settle it as indeterminate with the block attached.
	seededAt := time.Now().UTC()

	require.NoError(t, queries.AcquireActionIntent(ctx, &db.ActionIntent{
		OperationID: "op-quarantine-fixture",
		Trigger:     string(audit.TriggerManual),
		Actor:       "fixture",
		TargetType:  string(audit.TargetContainer),
		TargetID:    auditTestQuarantineID,
		Action:      "container.restart",
		StartedAt:   seededAt,
	}), "seed intent")

	claimed, err := queries.SettleAction(ctx, &db.SettleActionParams{
		Audit: db.InsertAuditEventParams{
			OperationID: "op-quarantine-fixture",
			Trigger:     string(audit.TriggerManual),
			Actor:       "fixture",
			TargetType:  string(audit.TargetContainer),
			TargetID:    auditTestQuarantineID,
			Action:      "container.restart",
			Result:      string(audit.ResultIndeterminate),
			StartedAt:   seededAt,
		},
		Quarantine: &db.ActionQuarantine{
			TargetType:  string(audit.TargetContainer),
			TargetID:    auditTestQuarantineID,
			OperationID: "op-quarantine-fixture",
			Reason:      "indeterminate_outcome",
			CreatedAt:   seededAt,
		},
	})
	require.NoError(t, err, "seed quarantine")
	require.True(t, claimed, "seeded settle must claim its intent")

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		testSrvURL+"/api/quarantines/container/"+auditTestQuarantineID+"/acknowledge",
		http.NoBody,
	)
	require.NoError(t, err)

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)

	defer resp.Body.Close()

	require.Equal(t, http.StatusNoContent, resp.StatusCode)

	_, err = queries.GetActionQuarantine(ctx, string(audit.TargetContainer), auditTestQuarantineID)
	require.ErrorIs(t, err, db.ErrNoQuarantine, "acknowledgement must clear the block")

	require.Eventually(t, func() bool {
		auditResp, getErr := doGet(
			ctx, testSrvURL,
			"/api/audit?target_id="+auditTestQuarantineID+"&action=quarantine.acknowledge",
		)
		if getErr != nil {
			return false
		}

		defer auditResp.Body.Close()

		var body struct {
			Events []struct {
				Action  string `json:"action"`
				Outcome *struct {
					Kind   string `json:"kind"`
					Reason *struct {
						Phase  string `json:"phase"`
						Reason string `json:"reason"`
					} `json:"reason"`
				} `json:"outcome"`
			} `json:"events"`
		}

		if json.NewDecoder(auditResp.Body).Decode(&body) != nil {
			return false
		}

		if len(body.Events) != 1 {
			return false
		}

		// The phrase the Activity row renders. Asserted through the API rather than off the row so
		// the outcome is proven to survive ParseOutcome, which omits anything it cannot name.
		outcome := body.Events[0].Outcome

		return outcome != nil && outcome.Kind == string(audit.KindReason) &&
			outcome.Reason != nil &&
			outcome.Reason.Phase == string(audit.PhaseCleared) &&
			outcome.Reason.Reason == string(audit.ReasonQuarantined)
	}, waitTimeout, waitPoll, "clearing a quarantine must be audited, with the phrase it renders")
}

func verifyNodePrunePlanAudit(
	t *testing.T,
	ctx context.Context,
	testSrvURL string,
	_ *db.Queries,
) {
	t.Helper()

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		testSrvURL+"/api/nodes/"+auditTestNodeID+"/prune/plan",
		http.NoBody,
	)
	require.NoError(t, err)

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)

	defer resp.Body.Close()

	require.Equal(t, http.StatusOK, resp.StatusCode)

	require.Eventually(t, func() bool {
		return nodePruneAuditRecorded(ctx, testSrvURL)
	}, waitTimeout, waitPoll)
}

// nodePruneAuditQuery finds every audited prune dispatched to the fixture node, whatever triggered
// it.
const nodePruneAuditQuery = "/api/audit?target_id=" + auditTestNodeID + "&action=node.prune"

// countAuditEvents reports how many events the query currently matches, so a test can assert that
// an action added one rather than that one exists.
func countAuditEvents(ctx context.Context, testSrvURL, query string) int {
	auditResp, err := doGet(ctx, testSrvURL, query)
	if err != nil {
		return 0
	}

	defer auditResp.Body.Close()

	if auditResp.StatusCode != http.StatusOK {
		return 0
	}

	var list struct {
		Events []struct {
			OperationID string `json:"operationId"`
		} `json:"events"`
	}

	if json.NewDecoder(auditResp.Body).Decode(&list) != nil {
		return 0
	}

	return len(list.Events)
}

func nodePruneAuditRecorded(ctx context.Context, testSrvURL string) bool {
	auditResp, err := doGet(ctx, testSrvURL, nodePruneAuditQuery)
	if err != nil {
		return false
	}

	defer auditResp.Body.Close()

	if auditResp.StatusCode != http.StatusOK {
		return false
	}

	var list struct {
		Events []struct {
			Result string `json:"result"`
		} `json:"events"`
	}

	if json.NewDecoder(auditResp.Body).Decode(&list) != nil {
		return false
	}

	for _, evt := range list.Events {
		if evt.Result == "success" {
			return true
		}
	}

	return false
}

// verifyNodePruneRunAudit exercises the node-scoped prune run. Like the job trigger it answers 202
// with a runId rather than an operationId, and it produces two audit events: the node.prune
// dispatch, and the run's own job.run recorded under the prune job's name once the background run
// finishes. Both are asserted, because either one alone would leave half the action unaccounted
// for — the dispatch says what was done to the node, the run says who asked and how it came out.
func verifyNodePruneRunAudit(
	t *testing.T,
	ctx context.Context,
	testSrvURL string,
	_ *db.Queries,
) {
	t.Helper()

	dispatchesBefore := countAuditEvents(ctx, testSrvURL, nodePruneAuditQuery)

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		testSrvURL+"/api/nodes/"+auditTestNodeID+"/prune",
		strings.NewReader(`{}`),
	)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)

	defer resp.Body.Close()

	require.Equal(t, http.StatusAccepted, resp.StatusCode)

	var accepted struct {
		RunID  string `json:"runId"`
		Status string `json:"status"`
	}

	err = json.NewDecoder(resp.Body).Decode(&accepted)
	require.NoError(t, err)
	require.NotEmpty(t, accepted.RunID)
	require.Equal(t, "running", accepted.Status)

	// Counted rather than merely present: the preview case above already recorded a successful
	// node.prune against this same node, so "an event exists" would be satisfied by that one
	// whether or not this run dispatched anything.
	require.Eventually(t, func() bool {
		return countAuditEvents(ctx, testSrvURL, nodePruneAuditQuery) > dispatchesBefore
	}, waitTimeout, waitPoll, "the prune dispatched to the node must be audited")

	require.Eventually(t, func() bool {
		return successAuditRecorded(ctx, testSrvURL, "/api/audit?target_id=prune&action=job.run")
	}, waitTimeout, waitPoll, "the run itself must be audited under the prune job")
}

// verifyMaintenanceJobRunAudit exercises the async maintenance job trigger separately from the
// generic driver above: a real (non-dry-run) trigger responds 202 with a runId, not an
// operationId, and its job.run audit event is only recorded once the background run finishes —
// so this polls /api/audit instead of asserting on the initial response body.
func verifyMaintenanceJobRunAudit(
	t *testing.T,
	ctx context.Context,
	testSrvURL string,
	_ *db.Queries,
) {
	t.Helper()

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		testSrvURL+"/api/jobs/digest-refresh/run",
		strings.NewReader(`{"dryRun":false}`),
	)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)

	defer resp.Body.Close()

	require.Equal(t, http.StatusAccepted, resp.StatusCode)

	var accepted struct {
		RunID  string `json:"runId"`
		Status string `json:"status"`
	}

	err = json.NewDecoder(resp.Body).Decode(&accepted)
	require.NoError(t, err)
	require.NotEmpty(t, accepted.RunID)
	require.Equal(t, "running", accepted.Status)

	require.Eventually(t, func() bool {
		return jobRunAuditRecorded(ctx, testSrvURL)
	}, waitTimeout, waitPoll)
}

func jobRunAuditRecorded(ctx context.Context, testSrvURL string) bool {
	return successAuditRecorded(
		ctx,
		testSrvURL,
		"/api/audit?target_id=digest-refresh&action=job.run",
	)
}

// successAuditRecorded reports whether the audit query names at least one successful event.
func successAuditRecorded(ctx context.Context, testSrvURL, query string) bool {
	auditResp, err := doGet(ctx, testSrvURL, query)
	if err != nil {
		return false
	}

	defer auditResp.Body.Close()

	if auditResp.StatusCode != http.StatusOK {
		return false
	}

	var list struct {
		Events []struct {
			Result string `json:"result"`
		} `json:"events"`
	}

	if json.NewDecoder(auditResp.Body).Decode(&list) != nil {
		return false
	}

	for _, evt := range list.Events {
		if evt.Result == "success" {
			return true
		}
	}

	return false
}

func apiObjectExists(ctx context.Context, testSrvURL, path string) bool {
	resp, err := doGet(ctx, testSrvURL, path)
	if err != nil {
		return false
	}

	defer resp.Body.Close()

	return resp.StatusCode == http.StatusOK
}

// TestMutatingRoutesProduceAuditEvents drives every mutating API route against
// a live server with a fake agent and asserts each one records a success audit
// event retrievable at the operationId returned by the handler.
//
//nolint:tparallel // subtests mutate shared inventory and must run in order (remove cases last)
func TestMutatingRoutesProduceAuditEvents(t *testing.T) {
	t.Parallel()

	testSrv, queries := newLiveServerWithQueries(t, auditBootstrapToken)
	agentID, rawToken := enrollTestAgent(t, testSrv.URL, auditBootstrapToken)
	auditComposeAgentID = agentID

	// The test's own context, not a waitTimeout budget: waitTimeout bounds one assertion, while
	// this context spans enrollment, seeding, the fake agent responder and every subtest below.
	// Giving the whole run the budget of a single assertion made the test fail on arithmetic
	// rather than on behavior — on a loaded machine the 5 seconds ran out partway through, and
	// every remaining subtest failed instantly with "context deadline exceeded" on a request that
	// was never sent.
	ctx := t.Context()

	conn := dialTestAgent(t, ctx, testSrv.URL, agentID, rawToken)

	sendTestMessage(t, ctx, conn, wire.TypeHello, wire.HelloPayload{
		Hostname:      "audit-host",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: testEngineVersion,
		SwarmRole:     "manager",
		// DockerAvailable must be true so the seeded node's agent status stays "online" (not
		// "degraded") — the node prune plan case needs an online agent to actually dispatch.
		DockerAvailable: true,
		// This agent's own node is auditTestNodeID — reported so the controller binds this agent
		// to it (internal/transport/hub/node_binding.go) and the node's agentId (needed to
		// dispatch node.prune to the right agent) comes from that binding, not from merely
		// reporting the node's facts.
		SelfNodeID: auditTestNodeID,
		// Said rather than inferred: without it the controller cannot tell an agent that will never
		// report Compose capability from one that has not reported yet, and the Compose refresh
		// case needs the second answer.
		ProtocolVersion: wire.ProtocolVersion,
	})

	seedAuditInventory(t, ctx, testSrv.URL, conn)
	seedComposeCapability(t, ctx, testSrv.URL, conn)

	// Started only after the last sendTestMessage: coder/websocket allows a
	// single concurrent writer, and the responder writes replies on conn.
	startFakeAgentResponder(ctx, conn)

	for _, testCase := range auditCoverageCases {
		t.Run(testCase.name, func(t *testing.T) {
			if testCase.verify != nil {
				testCase.verify(t, ctx, testSrv.URL, queries)

				return
			}

			path := testCase.path
			if testCase.agentScoped {
				path += agentID
			}

			req, err := http.NewRequestWithContext(
				ctx,
				testCase.method,
				testSrv.URL+path,
				http.NoBody,
			)
			require.NoError(t, err)

			resp, err := http.DefaultClient.Do(req)
			require.NoError(t, err)

			defer resp.Body.Close()

			body, readErr := io.ReadAll(resp.Body)
			require.NoError(t, readErr)
			require.Equalf(t, http.StatusAccepted, resp.StatusCode, "body: %s", body)

			var accepted struct {
				OperationID string `json:"operationId"`
			}

			require.NoError(t, json.Unmarshal(body, &accepted))
			require.NotEmpty(t, accepted.OperationID)

			auditResp, err := doGet(ctx, testSrv.URL, "/api/audit/"+accepted.OperationID)
			require.NoError(t, err)

			defer auditResp.Body.Close()

			require.Equal(t, http.StatusOK, auditResp.StatusCode)

			var event struct {
				Action     string  `json:"action"`
				Result     string  `json:"result"`
				TargetID   string  `json:"targetId"`
				TargetType string  `json:"targetType"`
				NodeID     *string `json:"nodeId"`
				Outcome    *struct {
					Kind      string                  `json:"kind"`
					Lifecycle *audit.LifecycleOutcome `json:"lifecycle"`
					Digest    *audit.DigestOutcome    `json:"digest"`
				} `json:"outcome"`
			}

			err = json.NewDecoder(auditResp.Body).Decode(&event)
			require.NoError(t, err)

			assert.Equal(t, testCase.wantAction, event.Action)
			assert.Equal(t, "success", event.Result)

			if testCase.wantTargetType != "" {
				assert.Equal(t, string(testCase.wantTargetType), event.TargetType,
					"the action must be audited under its own target type")
			}

			if testCase.wantOutcome != nil {
				require.NotNil(t, event.Outcome,
					"the row must carry the outcome its Activity phrase is rendered from")
				assert.Equal(t, string(audit.KindLifecycle), event.Outcome.Kind)
				assert.Equal(t, testCase.wantOutcome, event.Outcome.Lifecycle)
			}

			if testCase.wantDigestChange != "" {
				require.NotNil(t, event.Outcome,
					"a refresh must record what it did to the digest")
				require.NotNil(t, event.Outcome.Digest)
				assert.Equal(t, testCase.wantDigestChange, event.Outcome.Digest.Change)
			}

			if testCase.agentScoped {
				// A volume's identity is (name, node). The audited target — which is also the
				// dispatch lease and quarantine key — must carry the node, or two nodes' volumes
				// sharing a name would share one lease, one quarantine and one ambiguous audit
				// trail that cannot say whose data was destroyed.
				// Colon-joined, not slash-joined: this same string keys the quarantine, and the
				// acknowledge route's {targetId} is a single path segment.
				assert.Equal(t, agentID+":"+auditTestVolumeName, event.TargetID,
					"the audited volume target must be node-qualified")
				assert.NotContains(t, event.TargetID, "/",
					"a target id with a path separator cannot be acknowledged through the API")
				require.NotNil(t, event.NodeID, "a volume removal must record the node it ran on")
				assert.Equal(t, auditTestNodeID, *event.NodeID)
			}
		})
	}
}

// TestMutatingSpecRoutesAreCovered enumerates POST/DELETE/PUT/PATCH routes in
// api/openapi.yaml and fails when one is neither exempt nor present in
// auditCoverageCases — so a new mutating endpoint cannot silently skip audit
// coverage.
func TestMutatingSpecRoutesAreCovered(t *testing.T) {
	t.Parallel()

	doc := loadOpenAPIDocument(t)

	covered := make(map[string]struct{}, len(auditCoverageCases))
	for _, testCase := range auditCoverageCases {
		covered[testCase.specRoute] = struct{}{}
	}

	var missing []string

	for path, item := range doc.Paths.Map() {
		for method := range item.Operations() {
			if method == http.MethodGet || method == http.MethodHead ||
				method == http.MethodOptions {
				continue
			}

			route := strings.ToUpper(method) + " " + path

			_, isExempt := auditExemptSpecRoutes[route]
			_, isCovered := covered[route]

			if !isExempt && !isCovered {
				missing = append(missing, route)
			}
		}
	}

	if len(missing) > 0 {
		t.Fatalf(
			"mutating spec routes without audit coverage (add to auditCoverageCases or auditExemptSpecRoutes):\n  %s",
			strings.Join(missing, "\n  "),
		)
	}
}

// verifyTerminalEndRequestedAudit opens a terminal session against the seeded container, ends it
// through the admin endpoint, and asserts the request was audited against the caller.
//
// The endpoint is not a dispatcher route, so it audits explicitly and fail-closed: the record is
// written before anything changes, and it names who asked rather than who owns the session.
func verifyTerminalEndRequestedAudit(
	t *testing.T,
	ctx context.Context,
	testSrvURL string,
	_ *db.Queries,
) {
	t.Helper()

	wsURL := "ws" + testSrvURL[len("http"):] +
		"/api/stream/terminal?containerId=" + auditTestContainerID + "&cols=80&rows=24"

	//nolint:bodyclose // response body consumed internally by websocket upgrade handshake
	browserConn, _, dialErr := websocket.Dial(ctx, withTicket(ctx, t, wsURL, ""), nil)
	require.NoError(t, dialErr, "open terminal session")

	defer browserConn.CloseNow()

	sessionID := awaitTerminalSessionID(t, ctx, testSrvURL)

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodDelete,
		testSrvURL+"/api/terminal/sessions/"+sessionID,
		http.NoBody,
	)
	require.NoError(t, err)

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)

	defer resp.Body.Close()

	require.Equal(t, http.StatusNoContent, resp.StatusCode)

	require.Eventually(t, func() bool {
		auditResp, getErr := doGet(
			ctx, testSrvURL,
			"/api/audit?target_id="+auditTestContainerID+"&action=terminal.end_requested",
		)
		if getErr != nil {
			return false
		}

		defer auditResp.Body.Close()

		var body struct {
			Events []struct {
				Action     string `json:"action"`
				TargetType string `json:"targetType"`
			} `json:"events"`
		}

		if json.NewDecoder(auditResp.Body).Decode(&body) != nil {
			return false
		}

		if len(body.Events) != 1 {
			return false
		}

		// The target type is what makes the row legal rather than merely present: a record filed
		// under the wrong type is a record nobody looking at the container will find.
		assert.Equal(t, string(audit.TargetContainer), body.Events[0].TargetType)

		return true
	}, waitTimeout, waitPoll, "ending a terminal session must be audited")
}

// awaitTerminalSessionID polls the session list until the freshly opened session appears. The
// WebSocket handshake returns before the controller has finished accepting the session, so the
// list is the observable point at which it exists.
func awaitTerminalSessionID(t *testing.T, ctx context.Context, testSrvURL string) string {
	t.Helper()

	var sessionID string

	require.Eventually(t, func() bool {
		listResp, getErr := doGet(ctx, testSrvURL, "/api/terminal/sessions")
		if getErr != nil {
			return false
		}

		defer listResp.Body.Close()

		var body struct {
			Items []struct {
				SessionID   string `json:"sessionId"`
				ContainerID string `json:"containerId"`
			} `json:"items"`
		}

		if json.NewDecoder(listResp.Body).Decode(&body) != nil {
			return false
		}

		for _, item := range body.Items {
			if item.ContainerID == auditTestContainerID {
				sessionID = item.SessionID

				return true
			}
		}

		return false
	}, waitTimeout, waitPoll, "the opened terminal session never appeared in the list")

	return sessionID
}

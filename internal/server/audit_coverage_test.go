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
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/transport/wire"
)

const (
	auditTestServiceID   = "svc-audit-coverage"
	auditTestContainerID = "cont-audit-coverage"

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
}{
	{
		name:       "container restart",
		method:     http.MethodPost,
		path:       "/api/containers/" + auditTestContainerID + "/restart",
		specRoute:  "POST /api/containers/{containerId}/restart",
		wantAction: string(wire.ActionContainerRestart),
	},
	{
		name:       "container stop",
		method:     http.MethodPost,
		path:       "/api/containers/" + auditTestContainerID + "/stop",
		specRoute:  "POST /api/containers/{containerId}/stop",
		wantAction: string(wire.ActionContainerStop),
	},
	{
		name:       "container remove",
		method:     http.MethodDelete,
		path:       "/api/containers/" + auditTestContainerID,
		specRoute:  "DELETE /api/containers/{containerId}",
		wantAction: string(wire.ActionContainerRemove),
	},
	{
		name:       "service restart",
		method:     http.MethodPost,
		path:       "/api/services/" + auditTestServiceID + "/restart",
		specRoute:  "POST /api/services/{serviceId}/restart",
		wantAction: string(wire.ActionServiceRestart),
	},
	{
		name:       "service refresh digest",
		method:     http.MethodPost,
		path:       "/api/services/" + auditTestServiceID + "/refresh-digest",
		specRoute:  "POST /api/services/{serviceId}/refresh-digest",
		wantAction: string(wire.ActionServiceDigestRefresh),
	},
	{
		name:       "service remove",
		method:     http.MethodDelete,
		path:       "/api/services/" + auditTestServiceID,
		specRoute:  "DELETE /api/services/{serviceId}",
		wantAction: string(wire.ActionServiceRemove),
	},
}

// auditExemptSpecRoutes are POST/DELETE spec routes that are not runtime
// mutations of Docker state: enrollment, log-stream lifecycle, debug.
var auditExemptSpecRoutes = map[string]struct{}{
	"POST /api/agents/enroll":                 {},
	"POST /api/containers/{containerId}/logs": {},
	"POST /api/services/{serviceId}/logs":     {},
	"DELETE /api/streams/{streamId}":          {},
	// Image-check endpoints query the remote registry; they do not mutate Docker state.
	"POST /api/images/check":               {},
	"POST /api/services/{serviceId}/check": {},
}

// startFakeAgentResponder answers every action.request envelope with a success
// action.result, echoing the envelope ID (the hub correlates by envelope ID).
// It stops on context cancellation or any read/write error.
func startFakeAgentResponder(ctx context.Context, conn *websocket.Conn) {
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

			result := wire.ActionResultPayload{
				OperationID: req.OperationID,
				Status:      wire.ActionStatusSuccess,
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
		},
	}

	sendTestMessage(t, ctx, conn, wire.TypeInventorySnapshot, snapshot)

	require.Eventually(t, func() bool {
		return apiObjectExists(ctx, testSrvURL, "/api/services/"+auditTestServiceID) &&
			apiObjectExists(ctx, testSrvURL, "/api/containers/"+auditTestContainerID)
	}, waitTimeout, waitPoll)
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

	testSrv := newLiveServer(t, auditBootstrapToken)
	agentID, rawToken := enrollTestAgent(t, testSrv.URL, auditBootstrapToken)

	ctx, cancel := context.WithTimeout(context.Background(), waitTimeout)
	defer cancel()

	conn := dialTestAgent(t, ctx, testSrv.URL, agentID, rawToken)

	sendTestMessage(t, ctx, conn, wire.TypeHello, wire.HelloPayload{
		Hostname:      "audit-host",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: testEngineVersion,
		SwarmRole:     "manager",
	})

	seedAuditInventory(t, ctx, testSrv.URL, conn)

	// Started only after the last sendTestMessage: coder/websocket allows a
	// single concurrent writer, and the responder writes replies on conn.
	startFakeAgentResponder(ctx, conn)

	for _, testCase := range auditCoverageCases {
		t.Run(testCase.name, func(t *testing.T) {
			req, err := http.NewRequestWithContext(
				ctx,
				testCase.method,
				testSrv.URL+testCase.path,
				http.NoBody,
			)
			require.NoError(t, err)

			resp, err := http.DefaultClient.Do(req)
			require.NoError(t, err)

			defer resp.Body.Close()

			require.Equal(t, http.StatusAccepted, resp.StatusCode)

			var accepted struct {
				OperationID string `json:"operationId"`
			}

			err = json.NewDecoder(resp.Body).Decode(&accepted)
			require.NoError(t, err)
			require.NotEmpty(t, accepted.OperationID)

			auditResp, err := doGet(ctx, testSrv.URL, "/api/audit/"+accepted.OperationID)
			require.NoError(t, err)

			defer auditResp.Body.Close()

			require.Equal(t, http.StatusOK, auditResp.StatusCode)

			var event struct {
				Action string `json:"action"`
				Result string `json:"result"`
			}

			err = json.NewDecoder(auditResp.Body).Decode(&event)
			require.NoError(t, err)

			assert.Equal(t, testCase.wantAction, event.Action)
			assert.Equal(t, "success", event.Result)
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

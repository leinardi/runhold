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
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/dockerclient"
)

// TestEngineInspect_DescribesTheEngineOnAnyNode pins the node inspect document against a real
// daemon. It replaced `docker node inspect`, a manager-only Swarm call that could only fail when the
// dispatch reached a worker's own agent — so the worker is the case that matters.
func TestEngineInspect_DescribesTheEngineOnAnyNode(t *testing.T) {
	requireCluster(t)

	// Every node, workers included: a worker is where the old manager-only call could only fail.
	hosts := map[string]string{}
	for _, node := range cluster.Nodes {
		hosts[node.Name] = node.DockerHost
	}

	for role, host := range hosts {
		t.Run(role, func(subT *testing.T) {
			cli, err := dockerclient.NewWithHost(host)
			require.NoError(subT, err, "create Runhold Docker client")
			subT.Cleanup(func() { _ = cli.Close() })

			raw, err := cli.EngineInspect(subT.Context())
			require.NoError(subT, err, "engine inspect")

			var doc map[string]json.RawMessage
			require.NoError(subT, json.Unmarshal(raw, &doc), "the document is a JSON object")

			for _, key := range []string{"ID", "ServerVersion", "NCPU", "MemTotal", "Swarm"} {
				assert.Contains(subT, doc, key)
			}

			for _, key := range []string{"HttpProxy", "HttpsProxy", "NoProxy", "SystemStatus", "SecurityOptions"} {
				assert.NotContains(subT, doc, key, "excluded field served")
			}

			//nolint:tagliatelle // the Engine API's own field names, which the document keeps
			var swarmInfo struct {
				LocalNodeState string `json:"LocalNodeState"`
			}
			require.NoError(subT, json.Unmarshal(doc["Swarm"], &swarmInfo))
			assert.Equal(
				subT,
				"active",
				swarmInfo.LocalNodeState,
				"a cluster node reports its Swarm membership",
			)
		})
	}
}

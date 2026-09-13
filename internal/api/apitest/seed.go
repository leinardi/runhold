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

package apitest

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/db"
)

// Seed defaults: what a fixture gets for every field it leaves at its zero value. The seed builders
// copy the overrides they are given and never modify them.
const (
	// DefaultAgentID is the agent a seeded agent gets when the fixture names none.
	DefaultAgentID = "agent-1"
	// TokenHash is a well-formed bcrypt hash for seeded agents; no test authenticates with it.
	TokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM." //nolint:gosec // a test fixture hash, not a credential

	defaultOS            = "linux"
	defaultArch          = "amd64"
	defaultEngineVersion = "27.0.0"
	defaultSwarmRole     = "worker"
	defaultAvailability  = "active"
	defaultNodeStatus    = "ready"
	defaultServiceMode   = "replicated"
)

// Now is the collection timestamp seed builders stamp on a row that does not set one: the current
// time, RFC 3339 UTC, the format the hub writes.
func Now() string {
	return time.Now().UTC().Format(time.RFC3339)
}

// SeedAgent inserts an agent row. Zero-valued fields take defaults: AgentID DefaultAgentID,
// TokenHash TokenHash, Hostname "<agentID>-host", OS linux, Arch amd64, EngineVersion 27.0.0,
// SwarmRole worker, EnrolledAt now.
//
// Seeding an agent that already exists with the same hostname, role, OS, arch and engine version is
// a no-op, so fixtures that each seed the agent their resource lives on can share one; seeding it
// with different values fails the test.
func SeedAgent(tb testing.TB, queries *db.Queries, overrides *db.InsertAgentParams) {
	tb.Helper()

	params := *overrides

	params.AgentID = orDefault(params.AgentID, DefaultAgentID)
	params.TokenHash = orDefault(params.TokenHash, TokenHash)
	params.Hostname = orDefault(params.Hostname, params.AgentID+"-host")
	params.OS = orDefault(params.OS, defaultOS)
	params.Arch = orDefault(params.Arch, defaultArch)
	params.EngineVersion = orDefault(params.EngineVersion, defaultEngineVersion)
	params.SwarmRole = orDefault(params.SwarmRole, defaultSwarmRole)

	if params.EnrolledAt.IsZero() {
		params.EnrolledAt = time.Now().UTC()
	}

	ctx := context.Background()

	err := queries.InsertAgent(ctx, &params)
	if err == nil {
		return
	}

	if !strings.Contains(err.Error(), "UNIQUE") {
		tb.Fatalf("seed agent %q: %v", params.AgentID, err)
	}

	existing, getErr := queries.GetAgentByID(ctx, params.AgentID)
	if getErr != nil {
		tb.Fatalf("seed agent %q: insert: %v; read existing row: %v", params.AgentID, err, getErr)
	}

	// Seeding the same agent again is only a no-op when it asks for the same agent: a fixture that
	// wanted different fields would otherwise run against a row it never wrote.
	if existing.Hostname != params.Hostname || existing.SwarmRole != params.SwarmRole ||
		existing.OS != params.OS || existing.Arch != params.Arch ||
		existing.EngineVersion != params.EngineVersion {
		tb.Fatalf("seed agent %q: already seeded with different fields", params.AgentID)
	}
}

// SetAgentStatus sets a seeded agent's status.
func SetAgentStatus(tb testing.TB, queries *db.Queries, agentID, status string) {
	tb.Helper()

	err := queries.UpdateAgentStatus(
		context.Background(),
		db.UpdateAgentStatusParams{AgentID: agentID, Status: status},
	)
	if err != nil {
		tb.Fatalf("set agent %q status: %v", agentID, err)
	}
}

// SeedNode upserts a node row. Zero-valued fields take defaults: Hostname the node ID, Role worker,
// Availability active, Status ready, EngineVersion 27.0.0, OS linux, Arch amd64, CollectedAt now.
func SeedNode(tb testing.TB, queries *db.Queries, overrides *db.UpsertNodeParams) {
	tb.Helper()

	params := *overrides

	params.Hostname = orDefault(params.Hostname, params.NodeID)
	params.Role = orDefault(params.Role, defaultSwarmRole)
	params.Availability = orDefault(params.Availability, defaultAvailability)
	params.Status = orDefault(params.Status, defaultNodeStatus)
	params.EngineVersion = orDefault(params.EngineVersion, defaultEngineVersion)
	params.OS = orDefault(params.OS, defaultOS)
	params.Arch = orDefault(params.Arch, defaultArch)
	params.CollectedAt = orDefault(params.CollectedAt, Now())

	err := queries.UpsertNode(context.Background(), &params)
	if err != nil {
		tb.Fatalf("seed node %q: %v", params.NodeID, err)
	}
}

// SeedService upserts a service row. Zero-valued fields take defaults: Name the service ID, Mode
// replicated, CollectedAt now. Nullable fields are left as given.
func SeedService(tb testing.TB, queries *db.Queries, overrides *db.UpsertServiceParams) {
	tb.Helper()

	params := *overrides

	params.Name = orDefault(params.Name, params.ServiceID)
	params.Mode = orDefault(params.Mode, defaultServiceMode)
	params.CollectedAt = orDefault(params.CollectedAt, Now())

	err := queries.UpsertService(context.Background(), &params)
	if err != nil {
		tb.Fatalf("seed service %q: %v", params.ServiceID, err)
	}
}

// SeedContainer upserts a container row. Zero-valued fields take defaults: Name the container ID,
// CollectedAt now. Nullable fields are left as given.
func SeedContainer(tb testing.TB, queries *db.Queries, overrides *db.UpsertContainerParams) {
	tb.Helper()

	params := *overrides

	params.Name = orDefault(params.Name, params.ContainerID)
	params.CollectedAt = orDefault(params.CollectedAt, Now())

	err := queries.UpsertContainer(context.Background(), &params)
	if err != nil {
		tb.Fatalf("seed container %q: %v", params.ContainerID, err)
	}
}

func orDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}

	return value
}

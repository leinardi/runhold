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

package consumers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/leinardi/runhold/internal/db"
)

// tombstoneKindService is the resource_tombstones kind for services — the only consumer type that
// can be tombstoned, since containers are pruned outright rather than tombstoned.
const tombstoneKindService = "service"

// snapshot is everything one projection reads, loaded once inside a single read transaction.
//
// The transaction is the point: sequential sqlc calls are not snapshot-consistent, and an agent's
// inventory landing between two of them could produce an answer assembled from two different states
// of the world — a container counted against a network that the same pass then reports as having no
// consumers. Consistency is the whole reason this projection is computed in one pass.
type snapshot struct {
	agents       []db.Agent
	nodes        []db.Node
	bindings     []db.AgentNodeBinding
	coverageRows []db.InventoryCoverage
	// composeDeclarations is what each agent's configured Compose projects declare, and
	// composeCoverage is whether that statement was whole. Loaded in the same transaction as the
	// resources they are matched against, so no page can mix a declaration set with an inventory
	// from a different moment.
	composeDeclarations []db.ComposeProjectDeclaration
	composeCoverage     []db.ComposeDeclarationCoverage
	containers          []db.Container
	services            []db.Service
	volumes             []db.Volume
	networks            []db.Network

	// networkIDs, configIDs and secretIDs preserve the listing order of the rows they came from,
	// so a projection's map keys are complete and its derived output is deterministic.
	networkIDs []string
	configIDs  []string
	secretIDs  []string

	// networkByID, networkIDsByName and networkIDsByAgentName resolve the three ObjectRef shapes
	// onto real networks — see wire.ObjectRef for why a declared reference may carry a name, or an
	// undecidable target, rather than an ID.
	networkByID           map[string]bool
	networkIDsByName      map[string][]string
	networkIDsByAgentName map[agentName][]string

	// configIDByName and secretIDByName resolve a reference that arrived carrying only a name.
	configIDByName map[string]string
	secretIDByName map[string]string

	// agentForNode and nodeForAgent are the swarm_node bindings in both directions, for the
	// coverage requirement set. bindingByAgent is every binding, of any state, for the Swarm
	// presence determination — which has to tell an absent binding apart from a definitive
	// "non_swarm" one.
	agentForNode   map[string]string
	nodeForAgent   map[string]string
	bindingByAgent map[string]*db.AgentNodeBinding

	// memberNodePresent is true when at least one node a confirmed leader still vouches for
	// exists. Deliberately not "any node row": rows are retained after a node departs
	// (migration 029), so their existence proves nothing about the present — see
	// Projector.swarmPresence.
	memberNodePresent bool

	// tombstonedServices are services the controller has authoritatively concluded no longer
	// exist. Their declarations must not sustain an "in use" answer.
	tombstonedServices map[string]bool
}

// agentName keys a name lookup that is only meaningful within one agent — a network name is unique
// per engine, not across a fleet.
type agentName struct {
	agentID string
	name    string
}

// loadSnapshot reads every table the projection needs inside one read transaction.
func (prj *Projector) loadSnapshot(ctx context.Context) (*snapshot, error) {
	readTx, qtx, err := prj.queries.BeginTx(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin consumer projection transaction: %w", err)
	}
	defer func() { _ = readTx.Rollback() }() // read-only: rollback is the normal exit

	snap := &snapshot{}

	err = snap.loadRows(ctx, qtx)
	if err != nil {
		return nil, err
	}

	err = readTx.Rollback()
	if err != nil && !errors.Is(err, sql.ErrTxDone) {
		return nil, fmt.Errorf("close consumer projection transaction: %w", err)
	}

	snap.index()

	return snap, nil
}

func (snap *snapshot) loadRows(ctx context.Context, qtx *db.Queries) error {
	var err error

	snap.composeDeclarations, err = qtx.ListComposeProjectDeclarations(ctx)
	if err != nil {
		return fmt.Errorf("list compose declarations: %w", err)
	}

	snap.composeCoverage, err = qtx.ListComposeDeclarationCoverage(ctx)
	if err != nil {
		return fmt.Errorf("list compose declaration coverage: %w", err)
	}

	snap.agents, err = qtx.ListAgents(ctx)
	if err != nil {
		return fmt.Errorf("list agents: %w", err)
	}

	snap.nodes, err = qtx.ListNodes(ctx)
	if err != nil {
		return fmt.Errorf("list nodes: %w", err)
	}

	snap.bindings, err = qtx.ListAgentNodeBindings(ctx)
	if err != nil {
		return fmt.Errorf("list bindings: %w", err)
	}

	snap.coverageRows, err = qtx.ListInventoryCoverage(ctx)
	if err != nil {
		return fmt.Errorf("list inventory coverage: %w", err)
	}

	snap.containers, err = qtx.ListContainers(ctx)
	if err != nil {
		return fmt.Errorf("list containers: %w", err)
	}

	snap.services, err = qtx.ListServices(ctx)
	if err != nil {
		return fmt.Errorf("list services: %w", err)
	}

	snap.volumes, err = qtx.ListVolumes(ctx)
	if err != nil {
		return fmt.Errorf("list volumes: %w", err)
	}

	snap.networks, err = qtx.ListNetworks(ctx)
	if err != nil {
		return fmt.Errorf("list networks: %w", err)
	}

	configs, err := qtx.ListConfigs(ctx)
	if err != nil {
		return fmt.Errorf("list configs: %w", err)
	}

	secrets, err := qtx.ListSecrets(ctx)
	if err != nil {
		return fmt.Errorf("list secrets: %w", err)
	}

	snap.indexObjects(configs, secrets)

	snap.tombstonedServices, err = qtx.ListResourceTombstonesByKind(ctx, tombstoneKindService)
	if err != nil {
		return fmt.Errorf("list service tombstones: %w", err)
	}

	return nil
}

func (snap *snapshot) indexObjects(configs []db.Config, secrets []db.Secret) {
	snap.configIDs = make([]string, 0, len(configs))
	snap.configIDByName = make(map[string]string, len(configs))

	for idx := range configs {
		snap.configIDs = append(snap.configIDs, configs[idx].ConfigID)
		snap.configIDByName[configs[idx].Name] = configs[idx].ConfigID
	}

	snap.secretIDs = make([]string, 0, len(secrets))
	snap.secretIDByName = make(map[string]string, len(secrets))

	for idx := range secrets {
		snap.secretIDs = append(snap.secretIDs, secrets[idx].SecretID)
		snap.secretIDByName[secrets[idx].Name] = secrets[idx].SecretID
	}
}

// index derives the lookup structures the projection walks, from the rows loaded above.
func (snap *snapshot) index() {
	snap.networkIDs = make([]string, 0, len(snap.networks))
	snap.networkByID = make(map[string]bool, len(snap.networks))
	snap.networkIDsByName = make(map[string][]string, len(snap.networks))
	snap.networkIDsByAgentName = make(map[agentName][]string, len(snap.networks))

	for idx := range snap.networks {
		net := &snap.networks[idx]

		snap.networkIDs = append(snap.networkIDs, net.NetworkID)
		snap.networkByID[net.NetworkID] = true
		snap.networkIDsByName[net.Name] = append(snap.networkIDsByName[net.Name], net.NetworkID)

		key := agentName{agentID: net.AgentID.String, name: net.Name}
		snap.networkIDsByAgentName[key] = append(snap.networkIDsByAgentName[key], net.NetworkID)
	}

	snap.agentForNode = make(map[string]string, len(snap.bindings))
	snap.nodeForAgent = make(map[string]string, len(snap.bindings))

	for idx := range snap.bindings {
		binding := &snap.bindings[idx]
		if binding.State != db.AgentNodeBindingStateSwarmNode || !binding.NodeID.Valid {
			continue
		}

		snap.agentForNode[binding.NodeID.String] = binding.AgentID
		snap.nodeForAgent[binding.AgentID] = binding.NodeID.String
	}

	snap.bindingByAgent = make(map[string]*db.AgentNodeBinding, len(snap.bindings))
	for idx := range snap.bindings {
		snap.bindingByAgent[snap.bindings[idx].AgentID] = &snap.bindings[idx]
	}

	for idx := range snap.nodes {
		// Only a node a confirmed leader still vouches for — a departed or never-confirmed row
		// proves nothing about the present.
		if snap.nodes[idx].IsCurrentMember() {
			snap.memberNodePresent = true

			break
		}
	}
}

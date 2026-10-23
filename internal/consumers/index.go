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
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/leinardi/runhold/internal/composelabels"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// consumerIndex maps each resource to everything observed using it.
//
// Three sources feed it, and the split is deliberate: containers supply *observed* use (this is
// attached right now), while Swarm services and configured Compose projects supply *declared* use
// (this is held whether or not anything is running — a service scaled to zero still owns its
// configs, and a stopped project still declares its network).
type consumerIndex struct {
	networks map[string][]Consumer
	volumes  map[VolumeKey][]Consumer
	configs  map[string][]Consumer
	secrets  map[string][]Consumer

	// composeUnmatched records, per agent and per kind, why a declared key could not be resolved to
	// a real object. A key that matches nothing is not an absence of use -- an `external:` network
	// or volume is declared by the project and created by someone else, so Compose never labels it
	// and nothing here can prove which object it is.
	//
	// Kept per kind because the two are separate questions: an unresolved volume key says nothing
	// about any network, and one string for both would let either poison the other.
	composeUnmatched map[unmatchedKey]string

	// seen deduplicates: the same consumer can reach one resource by more than one route (a
	// service declaring a network by name that also resolves through an endpoint, say).
	seen map[dedupKey]bool

	// projectContainers is each Compose project's containers, by agent and project, so a project
	// whose own containers already list a resource is not listed a second time beside them.
	projectContainers map[string]map[string]bool
}

type dedupKey struct {
	resource string
	consumer string
}

// buildConsumerIndex walks containers and services once each, attributing every reference it can
// resolve to a real resource.
func buildConsumerIndex(snap *snapshot) *consumerIndex {
	idx := &consumerIndex{
		networks:          make(map[string][]Consumer),
		volumes:           make(map[VolumeKey][]Consumer),
		configs:           make(map[string][]Consumer),
		secrets:           make(map[string][]Consumer),
		composeUnmatched:  make(map[unmatchedKey]string),
		seen:              make(map[dedupKey]bool),
		projectContainers: make(map[string]map[string]bool),
	}

	idx.addContainerConsumers(snap)
	idx.addServiceConsumers(snap)
	idx.addComposeConsumers(snap)

	return idx
}

// addComposeConsumers attributes what an agent's configured Compose projects declare.
//
// Project-level, not per service: `config --hash` cannot yield membership, and the only way to get
// exact per-service edges is to render the full config, which resolves environment values and
// secrets Runhold has no business reading. So a declared network or volume is used by *the
// project*. That over-reports which consumer holds a resource and can never report a false safe,
// which is the only direction that matters here.
//
// **Matching is through Compose's own labels, never by name.** `config --networks` and
// `--volumes` return Compose's logical model keys, and Compose maps a key to a real Docker name by
// prefixing the project — except for a `name:` or `external:` resource, where it does not. Guessing
// "<project>_<key>" would attribute the wrong object in one direction and miss the right one in the
// other; worse, it would let an unrelated resource that happens to match the pattern be marked in
// use. A key whose real object cannot be proven through the labels attributes nothing and stays
// unknown, which is the honest answer and the one the spec commits to.
func (idx *consumerIndex) addComposeConsumers(snap *snapshot) {
	networks, volumes := composeLabelIndex(snap)

	for dIdx := range snap.composeDeclarations {
		declared := &snap.composeDeclarations[dIdx]

		consumer := Consumer{
			Type: ConsumerComposeProject,
			// Scoped by agent, because two agents may each run a project of the same name and they
			// are different projects: one node's `media` is not the other's.
			ID:   projectConsumerID(declared.AgentID, declared.Project),
			Name: declared.Project,
		}

		for _, networkKey := range declared.NetworkKeys {
			matched := idx.matchNetworks(networks, declared, networkKey, consumer)
			if !matched {
				idx.unmatched(declared, kindNetwork, networkKey)
			}
		}

		for _, volumeKey := range declared.VolumeKeys {
			// A volume is node-scoped, so only the declaring agent's own volumes can be the ones
			// this project means.
			key := composeKey{
				agentID: declared.AgentID,
				project: declared.Project,
				name:    volumeKey,
			}

			names := volumes[key]
			if len(names) == 0 {
				idx.unmatched(declared, kindVolume, volumeKey)

				continue
			}

			for _, volumeName := range names {
				volume := VolumeKey{VolumeName: volumeName, AgentID: declared.AgentID}
				if idx.listsProjectContainer(idx.volumes[volume], consumer.ID) {
					continue
				}

				idx.addVolume(volume, consumer)
			}
		}
	}
}

// matchNetworks attributes one declared network key, and reports whether anything matched.
//
// Two lookups, because a Compose network is not always node-local: an `overlay` network on a Swarm
// host is swarm-scoped and therefore cluster-wide, and the agent on its row is only the last agent
// to report it — which may be a worker that has nothing to do with the project. Scoping that
// lookup by agent would silently fail to match whenever another node reported the network last.
func (idx *consumerIndex) matchNetworks(
	networks map[composeKey][]string,
	declared *db.ComposeProjectDeclaration,
	networkKey string,
	consumer Consumer,
) bool {
	lookups := []composeKey{
		{agentID: declared.AgentID, project: declared.Project, name: networkKey},
		{cluster: true, project: declared.Project, name: networkKey},
	}

	matched := false

	for _, key := range lookups {
		for _, networkID := range networks[key] {
			matched = true

			if idx.listsProjectContainer(idx.networks[networkID], consumer.ID) {
				continue
			}

			idx.addNetwork(networkID, consumer)
		}
	}

	return matched
}

// projectConsumerID is a Compose project's consumer identity: scoped by agent, since one node's
// `media` is not another's.
func projectConsumerID(agentID, project string) string {
	return agentID + "/" + project
}

func (idx *consumerIndex) noteProjectContainer(projectID, containerID string) {
	members := idx.projectContainers[projectID]
	if members == nil {
		members = make(map[string]bool)
		idx.projectContainers[projectID] = members
	}

	members[containerID] = true
}

// listsProjectContainer reports whether a resource's consumers already include one of the project's
// own containers. The project's declaration is then the same use those containers show, and a
// second row for the project would count one workload twice; the project row stands only for a
// resource no container of it lists, which is a stopped project's declared use.
func (idx *consumerIndex) listsProjectContainer(consumers []Consumer, projectID string) bool {
	members := idx.projectContainers[projectID]

	for _, consumer := range consumers {
		if consumer.Type == ConsumerContainer && members[consumer.ID] {
			return true
		}
	}

	return false
}

// unmatched records that a declared key names an object nothing here can identify.
//
// The reachable case is `external: true`, and any resource a project adopts rather than creates:
// Compose lists the key but never labels the object, so no label can prove which one it means. What
// follows from that is narrow and deliberate: an unlabeled resource of the same kind on the same
// agent might be the one the project uses, so those cannot be called unused. A resource that
// carries Compose labels is already identified and cannot be the unresolved one, and a resource
// something else uses is in use regardless.
func (idx *consumerIndex) unmatched(
	declared *db.ComposeProjectDeclaration,
	kind resourceKind,
	name string,
) {
	key := unmatchedKey{agentID: declared.AgentID, kind: kind}
	if idx.composeUnmatched[key] != "" {
		return
	}

	idx.composeUnmatched[key] = fmt.Sprintf(
		"the Compose project %q declares a %s (%q) that no Compose-labeled resource matches, so an "+
			"unlabeled %s here may be the one it uses",
		declared.Project,
		kind,
		name,
		kind,
	)
}

// unmatchedFor reports why one agent's declarations of one kind are unresolved, empty when they all
// resolved.
func (idx *consumerIndex) unmatchedFor(agentID string, kind resourceKind) string {
	return idx.composeUnmatched[unmatchedKey{agentID: agentID, kind: kind}]
}

// unmatchedAnywhere reports the same for the cluster-wide answers no single agent owns, in agent
// order so two identical projections produce the same reason rather than whichever the map yielded
// first.
func (idx *consumerIndex) unmatchedAnywhere(kind resourceKind) string {
	agents := make([]string, 0, len(idx.composeUnmatched))

	for key := range idx.composeUnmatched {
		if key.kind == kind {
			agents = append(agents, key.agentID)
		}
	}

	if len(agents) == 0 {
		return ""
	}

	sort.Strings(agents)

	return idx.composeUnmatched[unmatchedKey{agentID: agents[0], kind: kind}]
}

// resourceKind names the two kinds a Compose project declares.
type resourceKind string

const (
	kindNetwork resourceKind = "network"
	kindVolume  resourceKind = "volume"
)

// unmatchedKey scopes an unresolved declaration to one agent and one kind.
type unmatchedKey struct {
	agentID string
	kind    resourceKind
}

// composeKey identifies one declared model key within one project, on one agent or cluster-wide.
//
// cluster is its own field rather than an empty agentID, because a *local* network can also have no
// agent -- its owner was removed, and the column was nulled. Folding that into the cluster-wide
// bucket would let any node's project of the same name claim it, which is exactly the cross-node
// attribution the scoping exists to prevent.
type composeKey struct {
	agentID string
	cluster bool
	project string
	name    string
}

// composeLabelIndex maps Compose's model keys to the real objects that carry its labels.
//
// Scoped by the agent that reported the object, because a Compose project belongs to one engine: a
// network on another node whose labels happen to name the same project is a different project's
// network, and attributing it would report a resource as held by a project that cannot reach it.
func composeLabelIndex(snap *snapshot) (
	networks map[composeKey][]string,
	volumes map[composeKey][]string,
) {
	networks = make(map[composeKey][]string, len(snap.networks))
	volumes = make(map[composeKey][]string, len(snap.volumes))

	for idx := range snap.networks {
		net := &snap.networks[idx]

		lbls := labels.DecodeNullJSONStrict(net.Labels)
		if lbls[composelabels.Project] == "" || lbls[composelabels.Network] == "" {
			continue
		}

		// A local network belongs to the engine that reported it; a swarm-scoped one is
		// cluster-wide and its agent column names only the last reporter, so it is matched by
		// project and key alone.
		key := composeKey{
			agentID: net.AgentID.String,
			cluster: net.Scope != dockerLocalScope,
			project: lbls[composelabels.Project],
			name:    lbls[composelabels.Network],
		}

		if key.cluster {
			key.agentID = ""
		}

		networks[key] = append(networks[key], net.NetworkID)
	}

	for idx := range snap.volumes {
		vol := &snap.volumes[idx]

		lbls := labels.DecodeNullJSONStrict(vol.Labels)
		if lbls[composelabels.Project] == "" || lbls[composelabels.Volume] == "" {
			continue
		}

		key := composeKey{
			agentID: vol.AgentID.String,
			project: lbls[composelabels.Project],
			name:    lbls[composelabels.Volume],
		}
		volumes[key] = append(volumes[key], vol.VolumeName)
	}

	return networks, volumes
}

// addContainerConsumers attributes live container attachments and mounts.
//
// A container's mere existence is the evidence, not its status: a stopped container still holds its
// network attachment and still mounts its volume, and removing either out from under it would break
// it the moment it starts again.
func (idx *consumerIndex) addContainerConsumers(snap *snapshot) {
	services := liveServicesByID(snap)

	for cIdx := range snap.containers {
		cont := &snap.containers[cIdx]
		consumer := containerConsumer(cont, services)
		agentID := cont.AgentID.String

		if consumer.Type == ConsumerContainer && cont.ComposeProject.Valid &&
			cont.ComposeProject.String != "" {
			idx.noteProjectContainer(
				projectConsumerID(agentID, cont.ComposeProject.String),
				consumer.ID,
			)
		}

		for _, ref := range decodeObjectRefs(cont.NetworksJSON) {
			for _, networkID := range snap.resolveNetworkRef(ref, agentID) {
				idx.addNetwork(networkID, consumer)
			}
		}

		for _, mnt := range decodeMountRefs(cont.MountsJSON) {
			// Only `volume` mounts name a volume; bind and tmpfs mounts have no name, and there is
			// no volume for them to consume.
			if mnt.Name == "" {
				continue
			}

			idx.addVolume(VolumeKey{VolumeName: mnt.Name, AgentID: agentID}, consumer)
		}
	}
}

// containerConsumer is who a container's observed use is attributed to.
//
// A Swarm task's container is its service's. The service is the workload an operator acts on, and
// it declares much of the same use itself, so naming the task container as well would list one
// workload twice and count it twice. A task container whose service is unknown or tombstoned stays
// a container consumer: its use is real, and nothing else would report it. Only the identity moves
// — the resource is in use either way.
func containerConsumer(cont *db.Container, services map[string]*db.Service) Consumer {
	if cont.SwarmServiceID.Valid {
		svc, ok := services[cont.SwarmServiceID.String]
		if ok {
			return Consumer{Type: ConsumerService, ID: svc.ServiceID, Name: svc.Name}
		}
	}

	return Consumer{Type: ConsumerContainer, ID: cont.ContainerID, Name: cont.Name}
}

// liveServicesByID indexes the services that still exist: every row the controller has not
// tombstoned.
func liveServicesByID(snap *snapshot) map[string]*db.Service {
	services := make(map[string]*db.Service, len(snap.services))

	for sIdx := range snap.services {
		svc := &snap.services[sIdx]
		if !snap.tombstonedServices[svc.ServiceID] {
			services[svc.ServiceID] = svc
		}
	}

	return services
}

// addServiceConsumers attributes Swarm service declarations.
//
// Tombstoned services are skipped: the controller has authoritatively concluded they no longer
// exist, and a resource is not in use by a service that is gone. Letting a tombstoned row sustain
// an "in use" answer would pin a resource as un-removable forever with nothing real behind it.
func (idx *consumerIndex) addServiceConsumers(snap *snapshot) {
	for sIdx := range snap.services {
		svc := &snap.services[sIdx]
		if snap.tombstonedServices[svc.ServiceID] {
			continue
		}

		consumer := Consumer{Type: ConsumerService, ID: svc.ServiceID, Name: svc.Name}

		for _, ref := range decodeObjectRefs(svc.NetworkRefsJSON) {
			// A service reference is cluster-wide, so it resolves against every network rather
			// than one agent's.
			for _, networkID := range snap.resolveNetworkRef(ref, "") {
				idx.addNetwork(networkID, consumer)
			}
		}

		for _, ref := range decodeObjectRefs(svc.ConfigRefsJSON) {
			if id := resolveObjectRef(ref, snap.configIDByName); id != "" {
				idx.add(idx.configs, id, consumer)
			}
		}

		for _, ref := range decodeObjectRefs(svc.SecretRefsJSON) {
			if id := resolveObjectRef(ref, snap.secretIDByName); id != "" {
				idx.add(idx.secrets, id, consumer)
			}
		}
	}
}

func (idx *consumerIndex) addNetwork(networkID string, consumer Consumer) {
	idx.add(idx.networks, networkID, consumer)
}

func (idx *consumerIndex) addVolume(key VolumeKey, consumer Consumer) {
	dedup := dedupKey{
		resource: "volume\x00" + key.AgentID + "\x00" + key.VolumeName,
		consumer: string(consumer.Type) + "\x00" + consumer.ID,
	}
	if idx.seen[dedup] {
		return
	}

	idx.seen[dedup] = true
	idx.volumes[key] = append(idx.volumes[key], consumer)
}

func (idx *consumerIndex) add(into map[string][]Consumer, resourceID string, consumer Consumer) {
	dedup := dedupKey{
		resource: resourceID,
		consumer: string(consumer.Type) + "\x00" + consumer.ID,
	}
	if idx.seen[dedup] {
		return
	}

	idx.seen[dedup] = true

	into[resourceID] = append(into[resourceID], consumer)
}

// resolveNetworkRef turns one wire.ObjectRef into the network IDs it refers to, honoring the three
// shapes that type defines (see wire.ObjectRef).
//
// An ID resolves to itself when the network is known. A name resolves to every network of that
// name — scoped to the reporting agent when one is given, since a network name is unique per engine
// rather than per fleet. An undecidable Target is tried as an ID first and then as a name, which is
// exactly the resolution the agent could not perform for itself: only here is the network inventory
// available to settle it.
//
// A reference that matches nothing yields nothing. That is deliberate and not a silent drop: the
// referenced network is not in inventory, so there is no resource for it to make in-use, and the
// coverage gate is what decides whether that absence means "safe" or "unknown".
func (snap *snapshot) resolveNetworkRef(ref wire.ObjectRef, agentID string) []string {
	if ref.ID != "" && snap.networkByID[ref.ID] {
		return []string{ref.ID}
	}

	if ref.Name != "" {
		if ids := snap.networksNamed(ref.Name, agentID); len(ids) > 0 {
			return ids
		}
	}

	if ref.Target != "" {
		if snap.networkByID[ref.Target] {
			return []string{ref.Target}
		}

		return snap.networksNamed(ref.Target, agentID)
	}

	return nil
}

// networksNamed resolves a network name, preferring the reporting agent's own networks when the
// caller has one. Falling back to a fleet-wide name match over-attributes rather than
// under-attributes, which is the safe direction: it can only ever make a network read as in use.
func (snap *snapshot) networksNamed(name, agentID string) []string {
	if agentID != "" {
		if ids := snap.networkIDsByAgentName[agentName{agentID: agentID, name: name}]; len(
			ids,
		) > 0 {
			return ids
		}
	}

	return snap.networkIDsByName[name]
}

// resolveObjectRef resolves a config or secret reference to its ID. Those references always carry
// both halves from Docker, so the ID is used directly; the name lookup is the fallback for a
// reference that somehow arrived with only a name.
func resolveObjectRef(ref wire.ObjectRef, idsByName map[string]string) string {
	if ref.ID != "" {
		return ref.ID
	}

	if ref.Name != "" {
		return idsByName[ref.Name]
	}

	return ""
}

// decodeObjectRefs parses a stored reference list. NULL means the reporting agent predates v0.6
// Phase 2.1 and does not report the field, and malformed content is treated the same way: in both
// cases there is no evidence here, which the coverage gate turns into unknown rather than safe.
func decodeObjectRefs(raw sql.NullString) []wire.ObjectRef {
	if !raw.Valid || raw.String == "" {
		return nil
	}

	var refs []wire.ObjectRef

	err := json.Unmarshal([]byte(raw.String), &refs)
	if err != nil {
		return nil
	}

	return refs
}

// decodeMountRefs parses a stored mount list, with the same NULL and malformed handling as
// decodeObjectRefs.
func decodeMountRefs(raw sql.NullString) []wire.MountRef {
	if !raw.Valid || raw.String == "" {
		return nil
	}

	var refs []wire.MountRef

	err := json.Unmarshal([]byte(raw.String), &refs)
	if err != nil {
		return nil
	}

	return refs
}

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

	"github.com/leinardi/runhold/internal/transport/wire"
)

// consumerIndex maps each resource to everything observed using it.
//
// Two sources feed it, and the split is deliberate: containers supply *observed* use (this is
// attached right now), Swarm services supply *declared* use (this is held whether or not a task is
// running — a service scaled to zero still owns its configs). Phase 6.2 adds a third, Compose
// project-level declarations, and it plugs in as another declared source rather than a rework.
type consumerIndex struct {
	networks map[string][]Consumer
	volumes  map[VolumeKey][]Consumer
	configs  map[string][]Consumer
	secrets  map[string][]Consumer

	// seen deduplicates: the same consumer can reach one resource by more than one route (a
	// service declaring a network by name that also resolves through an endpoint, say).
	seen map[dedupKey]bool
}

type dedupKey struct {
	resource string
	consumer string
}

// buildConsumerIndex walks containers and services once each, attributing every reference it can
// resolve to a real resource.
func buildConsumerIndex(snap *snapshot) *consumerIndex {
	idx := &consumerIndex{
		networks: make(map[string][]Consumer),
		volumes:  make(map[VolumeKey][]Consumer),
		configs:  make(map[string][]Consumer),
		secrets:  make(map[string][]Consumer),
		seen:     make(map[dedupKey]bool),
	}

	idx.addContainerConsumers(snap)
	idx.addServiceConsumers(snap)

	return idx
}

// addContainerConsumers attributes live container attachments and mounts.
//
// A container's mere existence is the evidence, not its status: a stopped container still holds its
// network attachment and still mounts its volume, and removing either out from under it would break
// it the moment it starts again.
func (idx *consumerIndex) addContainerConsumers(snap *snapshot) {
	for cIdx := range snap.containers {
		cont := &snap.containers[cIdx]
		consumer := Consumer{
			Type: ConsumerContainer,
			ID:   cont.ContainerID,
			Name: cont.Name,
		}
		agentID := cont.AgentID.String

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

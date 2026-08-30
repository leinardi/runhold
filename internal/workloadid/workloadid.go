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

// Package workloadid encodes and decodes the identity of a workload.
//
// A Swarm service already has an identity Docker assigned it, and that is used bare — every deep
// link shipped before v0.6 keeps working, which is the whole reason not to re-encode it. A Compose
// service and a standalone container do not: a Compose service is (node, project, service) and a
// standalone container is (node, container), and neither tuple survives a URL path segment intact.
//
// The kind is carried by an explicit prefix rather than inferred from the string's shape. Shape
// detection would have to guess — a 64-hex Docker ID and a base64url payload are both opaque
// strings — and a wrong guess routes an action at the wrong object. The payload is versioned so a
// later field can be added without a decoder having to guess which layout it is looking at.
package workloadid

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Kind is what a decoded id refers to.
type Kind string

// The three workload kinds.
const (
	KindSwarm      Kind = "swarm"
	KindCompose    Kind = "compose"
	KindStandalone Kind = "standalone"
)

// Prefixes. A bare id with neither prefix is a Swarm service ID.
const (
	composePrefix    = "cmp_"
	standalonePrefix = "ctr_"
)

// payloadVersion is the identity layout this package writes. A decoder rejects anything else rather
// than guessing which fields a future version means.
const payloadVersion = 1

// ErrMalformed reports an id that is not one this package could have produced.
var ErrMalformed = errors.New("malformed workload id")

// ID is a decoded workload identity.
type ID struct {
	Kind Kind
	// ServiceID is set for KindSwarm.
	ServiceID string
	// AgentID scopes the Compose and standalone kinds. Two nodes each running a project called
	// "media" are running two unrelated projects, and two nodes can hold containers with the same
	// name — so identity without the node is not identity.
	AgentID string
	// Project and Service are set for KindCompose.
	Project string
	Service string
	// ContainerID is set for KindStandalone.
	ContainerID string
}

// payload is the wire form inside the base64url segment.
type payload struct {
	Version     int    `json:"v"`
	AgentID     string `json:"agentId,omitempty"`
	Project     string `json:"project,omitempty"`
	Service     string `json:"service,omitempty"`
	ContainerID string `json:"containerId,omitempty"`
}

// Swarm returns the id for a Swarm service: its Docker service ID, unchanged.
func Swarm(serviceID string) string {
	return serviceID
}

// Compose returns the id for a Compose service on one node.
func Compose(agentID, project, service string) string {
	return encode(composePrefix, payload{
		Version: payloadVersion,
		AgentID: agentID,
		Project: project,
		Service: service,
	})
}

// Standalone returns the id for a standalone container on one node.
func Standalone(agentID, containerID string) string {
	return encode(standalonePrefix, payload{
		Version:     payloadVersion,
		AgentID:     agentID,
		ContainerID: containerID,
	})
}

// Parse decodes an id.
//
// An unprefixed id is a Swarm service ID and is returned as-is: that is the compatibility path, and
// it is why the prefixes exist on the other two rather than on all three.
func Parse(encoded string) (ID, error) {
	switch {
	case encoded == "":
		return ID{}, fmt.Errorf("%w: empty", ErrMalformed)

	case strings.HasPrefix(encoded, composePrefix):
		load, err := decode(encoded, composePrefix)
		if err != nil {
			return ID{}, err
		}

		if load.Project == "" || load.Service == "" {
			return ID{}, fmt.Errorf("%w: compose id without a project and service", ErrMalformed)
		}

		return ID{
			Kind:    KindCompose,
			AgentID: load.AgentID,
			Project: load.Project,
			Service: load.Service,
		}, nil

	case strings.HasPrefix(encoded, standalonePrefix):
		load, err := decode(encoded, standalonePrefix)
		if err != nil {
			return ID{}, err
		}

		if load.ContainerID == "" {
			return ID{}, fmt.Errorf("%w: standalone id without a container", ErrMalformed)
		}

		return ID{
			Kind:        KindStandalone,
			AgentID:     load.AgentID,
			ContainerID: load.ContainerID,
		}, nil

	default:
		return ID{Kind: KindSwarm, ServiceID: encoded}, nil
	}
}

func encode(prefix string, load payload) string {
	// SetEscapeHTML(false), because json.Marshal would escape &, < and > as \u0026 and friends
	// while JSON.stringify in the browser leaves them alone. Project and service names are
	// arbitrary strings — anything can set those labels — so a project called "black&white" would
	// otherwise produce two different ids for one workload, and the link the UI minted would
	// address nothing.
	var buf bytes.Buffer

	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)

	// Cannot fail: every field is a string or an int. If it somehow did, the result is a prefix
	// with no payload, which Parse rejects — an id that addresses nothing, never one that
	// addresses the wrong workload.
	err := enc.Encode(load)
	if err != nil {
		return prefix
	}

	// Encode appends a newline; it is not part of the payload.
	return prefix + base64.RawURLEncoding.EncodeToString(bytes.TrimRight(buf.Bytes(), "\n"))
}

func decode(encoded, prefix string) (payload, error) {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(encoded, prefix))
	if err != nil {
		return payload{}, fmt.Errorf("%w: not base64url", ErrMalformed)
	}

	var load payload

	err = json.Unmarshal(raw, &load)
	if err != nil {
		return payload{}, fmt.Errorf("%w: payload is not the expected object", ErrMalformed)
	}

	// A version this package does not know is refused rather than read optimistically: the fields
	// it would read might mean something else entirely in that layout.
	if load.Version != payloadVersion {
		return payload{}, fmt.Errorf(
			"%w: unsupported identity version %d",
			ErrMalformed,
			load.Version,
		)
	}

	return load, nil
}

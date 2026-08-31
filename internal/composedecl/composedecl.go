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

// Package composedecl is the contract for what an agent's Compose projects declare: the bounds both
// sides hold to, and the sanitizing the controller applies before any of it is stored.
//
// One rule shapes all of it. A set that does not fit is reported as incomplete, never truncated
// into something that reads as authoritative — because the whole point of these declarations is to
// keep a network or volume from being called safe to remove while a project still declares it, and
// a set that silently lost entries would do exactly that. Degrade to unknown; never to a confident
// wrong answer.
//
// The caps are not decoration. Both ends of the agent websocket SetReadLimit to
// wire.MaxMessageBytes, so an oversized envelope does not arrive truncated — it kills the
// connection, and a snapshot that always exceeds the limit becomes a permanent reconnect loop.
package composedecl

import (
	"encoding/json"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/leinardi/runhold/internal/transport/wire"
)

// Bounds on one snapshot. Numbers, not judgment calls, so the agent and the controller agree on
// what fits without either having to guess what the other will accept.
const (
	// MaxProjects is the number of projects one envelope may carry.
	MaxProjects = 64
	// MaxServices is the number of services one project may declare.
	MaxServices = 256
	// MaxNetworkKeys and MaxVolumeKeys bound one project's declared resources.
	MaxNetworkKeys = 128
	MaxVolumeKeys  = 128
	// MaxNameBytes bounds any single project, service, network or volume name.
	MaxNameBytes = 256
	// MaxReasonBytes bounds the incompleteness reason.
	MaxReasonBytes = 512
	// MaxEncodedBytes is the largest encoded envelope that may be sent: a quarter of the 4 MiB wire
	// limit, leaving room for framing and for fields this schema does not have yet.
	MaxEncodedBytes = 1024 * 1024
)

// Snapshot is a sanitized project set, as stored and as read back.
//
// It carries no agent or session identity of its own; the caller holds those, taken from the
// authenticated connection rather than from anything the agent said.
type Snapshot struct {
	Generation       int64
	CollectedAt      time.Time
	Complete         bool
	IncompleteReason string
	Projects         []Project
}

// Project is one project's declarations, sanitized.
type Project struct {
	Project     string
	Services    []string
	NetworkKeys []string
	VolumeKeys  []string
}

// Sanitize turns what an agent sent into what the controller is willing to store.
//
// A schema version this build does not understand is refused outright rather than reinterpreted: a
// newer agent's meaning is not something to guess at, and guessing here would silently change which
// resources are reported as in use. Everything else is bounded, deduplicated and sorted, and any
// bound that had to be applied clears Complete — the caller then treats coverage as unknown, which
// keeps a partial set from being read as the whole truth.
func Sanitize(snapshot *wire.ComposeProjectsSnapshot) (*Snapshot, bool) {
	if snapshot == nil ||
		snapshot.Version <= 0 ||
		snapshot.Version > wire.ComposeProjectsSnapshotVersion {
		return nil, false
	}

	result := &Snapshot{
		Generation:       snapshot.Generation,
		CollectedAt:      snapshot.CollectedAt,
		Complete:         snapshot.Complete,
		IncompleteReason: truncate(snapshot.IncompleteReason, MaxReasonBytes),
	}

	projects := snapshot.Projects
	if len(projects) > MaxProjects {
		projects = projects[:MaxProjects]

		result.incomplete("the agent reported more Compose projects than one snapshot may carry")
	}

	seen := make(map[string]bool, len(projects))

	for idx := range projects {
		name := strings.TrimSpace(projects[idx].Project)

		// A nameless project matches no workload, and a repeated one leaves two answers to the same
		// question with nothing to choose between them.
		if name == "" || len(name) > MaxNameBytes || seen[name] {
			result.incomplete("the agent reported a project with no usable name, or the same " +
				"project twice")

			continue
		}

		seen[name] = true

		result.Projects = append(result.Projects, Project{
			Project:     name,
			Services:    result.names(projects[idx].Services, MaxServices, "services"),
			NetworkKeys: result.names(projects[idx].NetworkKeys, MaxNetworkKeys, "networks"),
			VolumeKeys:  result.names(projects[idx].VolumeKeys, MaxVolumeKeys, "volumes"),
		})
	}

	sort.Slice(result.Projects, func(i, j int) bool {
		return result.Projects[i].Project < result.Projects[j].Project
	})

	return result, true
}

// names bounds, deduplicates and sorts one declared name list.
//
// A name that does not fit is dropped and the snapshot stops being complete, rather than being
// stored in a form nothing can match: these are Compose model keys, and half of one names nothing.
func (s *Snapshot) names(values []string, limit int, kind string) []string {
	if len(values) > limit {
		values = values[:limit]

		s.incomplete("the agent reported more " + kind + " than one project may declare")
	}

	result := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))

	for _, value := range values {
		name := strings.TrimSpace(value)
		if name == "" || len(name) > MaxNameBytes {
			s.incomplete("the agent reported a " + kind + " entry with no usable name")

			continue
		}

		if seen[name] {
			continue
		}

		seen[name] = true

		result = append(result, name)
	}

	sort.Strings(result)

	if len(result) == 0 {
		return nil
	}

	return result
}

// incomplete records that this snapshot no longer describes everything, keeping the first reason
// and noting that others followed rather than growing one string per problem.
func (s *Snapshot) incomplete(reason string) {
	s.Complete = false

	switch {
	case s.IncompleteReason == "":
		s.IncompleteReason = reason
	case strings.HasSuffix(s.IncompleteReason, " (and more)"):
	default:
		s.IncompleteReason += " (and more)"
	}
}

// FitsWire reports whether an envelope encodes within MaxEncodedBytes.
//
// Checked by the producer before sending, because the failure mode on the other side is not a
// rejected message: both ends set a read limit at wire.MaxMessageBytes, so an oversized envelope
// drops the connection, and one that is always oversized reconnects forever.
func FitsWire(snapshot *wire.ComposeProjectsSnapshot) (fits bool, encodedBytes int) {
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return false, 0
	}

	return len(encoded) <= MaxEncodedBytes, len(encoded)
}

// truncate cuts to a byte budget without splitting a rune.
func truncate(value string, limit int) string {
	if len(value) <= limit {
		return value
	}

	cut := limit
	for cut > 0 && !utf8.RuneStart(value[cut]) {
		cut--
	}

	return value[:cut]
}

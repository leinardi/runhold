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

package collector

import (
	"log/slog"
	"strings"
	"time"

	"github.com/moby/moby/api/types/events"

	"github.com/leinardi/runhold/internal/composelabels"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/stacklabels"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// swarmServiceIDLabel is the Docker label Swarm stamps on every task container, linking it
// back to the owning service.
const swarmServiceIDLabel = "com.docker.swarm.service.id"

// nanosPerSecond converts the daemon's TimeNano field to a time.Time.
const nanosPerSecond = int64(time.Second)

// nameAttribute is the actor attribute holding the object's human-readable name.
const nameAttribute = "name"

// execActionPrefix is what every exec action starts with. "exec_create" and "exec_start" carry the
// command as a ": <cmd>" suffix, while "exec_die" and "exec_detach" do not, so the match has to be
// by prefix rather than by equality.
const execActionPrefix = "exec_"

// eventAttributeAllowlist is the exact set of Docker actor attributes forwarded to the
// controller and persisted. Docker puts *every* label of the object into Actor.Attributes,
// which may include operator-authored values that are none of Runhold's business — so the
// forwarded set is an allow-list of identity/outcome keys rather than a deny-list.
var eventAttributeAllowlist = map[string]bool{
	nameAttribute:                 true, // actor name (container/service/network/volume)
	"image":                       true, // container image reference
	"exitCode":                    true, // container die/stop exit status
	"signal":                      true, // container kill signal
	"driver":                      true, // network/volume driver
	"type":                        true, // network type (bridge/overlay/...)
	"container":                   true, // network connect/disconnect member
	"replicas.new":                true, // swarm service scale transition
	"replicas.old":                true,
	"updatestate.new":             true, // swarm rollout state transition
	"updatestate.old":             true,
	stacklabels.Namespace:         true, // stack correlation
	composelabels.Project:         true, // compose correlation
	composelabels.Service:         true,
	"com.docker.swarm.service.id": true,
	"com.docker.swarm.task.id":    true,
}

// forwardDockerEvent sends the raw daemon event to the controller as a docker.event message.
// This is deliberately separate from the inventory delta the same event triggers: the delta
// re-collects current state, while this preserves the individual event for the persisted
// service timeline (roadmap §16.5).
func forwardDockerEvent(msg *events.Message, sendFn SendFn) {
	payload := dockerEventPayload(msg)
	if payload == nil {
		return
	}

	err := sendFn(wire.TypeDockerEvent, payload)
	if err != nil {
		logger.L().Warn("forward docker event failed",
			slog.String("type", payload.Type),
			slog.String("action", payload.Action),
			slog.String("err", err.Error()),
		)
	}
}

// isExecAction reports whether an action describes a command run inside a container.
//
// Nothing this collector records changes when one does: an exec creates no container, and changes
// no state, image, mount, network or label. What it does do is arrive constantly — a container
// with a healthcheck emits exec_create, exec_start and exec_die on every probe, so a settled host
// of ~70 health-checked containers produces several of these a second and nothing else.
//
// The drop is here rather than in the daemon's own event filter because Docker's `event` filter is
// an allowlist with no negation (daemon/events/filter.go). Naming the actions Runhold wants would
// silently blind the agent to any action a later Docker adds, and such a list would have to
// include health_status — which switches every value of the `event` key from exact to prefix
// matching, making the whole filter fuzzy.
func isExecAction(action events.Action) bool {
	return strings.HasPrefix(string(action), execActionPrefix)
}

// dockerEventPayload maps a daemon event onto the wire payload, returning nil for event
// types Runhold does not track and for exec actions.
func dockerEventPayload(msg *events.Message) *wire.DockerEventPayload {
	// Also checked by handleEvent, which returns before ever reaching here. Repeated rather than
	// relied upon: this is the seam that decides what a daemon event turns into, and an answer
	// that is only correct because of what its one caller happens to do is not an answer.
	if isExecAction(msg.Action) {
		return nil
	}

	switch msg.Type {
	case events.ContainerEventType,
		events.ServiceEventType,
		events.NetworkEventType,
		events.VolumeEventType:
	case events.BuilderEventType,
		events.ConfigEventType,
		events.DaemonEventType,
		events.ImageEventType,
		events.NodeEventType,
		events.PluginEventType,
		events.SecretEventType:
		return nil
	default:
		return nil
	}

	attributes := allowedAttributes(msg.Actor.Attributes)

	payload := &wire.DockerEventPayload{
		Type:       string(msg.Type),
		Action:     string(msg.Action),
		ActorID:    msg.Actor.ID,
		ActorName:  attributes[nameAttribute],
		Scope:      msg.Scope,
		Attributes: attributes,
		OccurredAt: eventTime(msg),
	}

	switch msg.Type {
	case events.ContainerEventType:
		payload.ContainerID = msg.Actor.ID
		payload.ServiceID = attributes[swarmServiceIDLabel]
	case events.ServiceEventType:
		payload.ServiceID = msg.Actor.ID
	case events.BuilderEventType,
		events.ConfigEventType,
		events.DaemonEventType,
		events.ImageEventType,
		events.NetworkEventType,
		events.NodeEventType,
		events.PluginEventType,
		events.SecretEventType,
		events.VolumeEventType:
		// no container/service correlation for these kinds
	}

	return payload
}

// allowedAttributes filters the daemon's actor attributes down to eventAttributeAllowlist.
func allowedAttributes(raw map[string]string) map[string]string {
	filtered := make(map[string]string, len(raw))

	for key, value := range raw {
		if eventAttributeAllowlist[key] {
			filtered[key] = value
		}
	}

	return filtered
}

// eventTime prefers the daemon's nanosecond timestamp and falls back to the second-precision
// one; both are zero on daemons that omit them, in which case the receive time is used.
func eventTime(msg *events.Message) time.Time {
	if msg.TimeNano != 0 {
		return time.Unix(msg.TimeNano/nanosPerSecond, msg.TimeNano%nanosPerSecond).UTC()
	}

	if msg.Time != 0 {
		return time.Unix(msg.Time, 0).UTC()
	}

	return time.Now().UTC()
}

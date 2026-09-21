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

package hub

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/leinardi/runhold/internal/composecap"
	"github.com/leinardi/runhold/internal/composedecl"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/metrics"
	"github.com/leinardi/runhold/internal/redact"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// handleHeartbeat processes a heartbeat envelope: refreshes last_seen_at, applies the agent's
// Docker health, and — for a v0.6+ agent (Report.Version gates this, since a pre-v0.6 agent's
// heartbeat decodes Report as its zero value, which must not be read as an explicit "no Swarm node
// ID" claim — see AgentReport's doc and deriveHeartbeatNodeBindingState) — refreshes its node
// binding.
func (hub *Hub) handleHeartbeat(ctx context.Context, sess *session, env *wire.Envelope) error {
	seenAt := time.Now().UTC()

	err := hub.queries.UpdateAgentLastSeen(ctx, db.UpdateAgentLastSeenParams{
		AgentID:    sess.agentID,
		LastSeenAt: seenAt,
	})
	if err != nil {
		return fmt.Errorf("update last_seen_at: %w", err)
	}

	metrics.SetAgentLastSeen(sess.agentID, seenAt)

	var heartbeat wire.HeartbeatPayload

	jsonErr := json.Unmarshal(env.Payload, &heartbeat)
	if jsonErr == nil {
		hub.updateDockerHealth(ctx, sess, heartbeat.DockerAvailable, heartbeat.DockerError)

		if heartbeat.Report.Version >= wire.AgentReportVersionNodeBinding {
			bindState, bindNodeID := deriveHeartbeatNodeBindingState(&heartbeat)
			hub.bindAgentNode(ctx, sess, bindState, bindNodeID)
		}

		hub.acceptComposeCapability(ctx, sess, heartbeat.Report.Compose)
		hub.acceptDiskTelemetry(ctx, sess, heartbeat.Report.Disk)
	}

	return nil
}

// acceptDiskTelemetry persists one host reading against the agent that sent it.
//
// An absent reading is not an absence of disk pressure and is never written as one: it means this
// agent has not sampled yet, was configured not to, or could not -- and the missing row already
// says so. A reading whose Available is false IS written, because "this host's data root cannot be
// seen from the agent" is a fact an operator needs told, and it is a different one from silence.
//
// Errors are logged rather than returned. Losing one sample costs one refresh of one host's disk
// figures, and the next is minutes away; dropping the session over it would cost far more.
func (hub *Hub) acceptDiskTelemetry(ctx context.Context, sess *session, disk *wire.DiskTelemetry) {
	if disk == nil {
		return
	}

	// Same fencing as every other heartbeat-borne fact: a message from a session that has already
	// been replaced must not overwrite what the current one reported.
	if !hub.isCurrentSession(sess) {
		return
	}

	params := &db.UpsertAgentTelemetryParams{
		AgentID:       sess.agentID,
		DiskAvailable: disk.Available,
		// Bounded and stripped like every other agent-reported string that lands in the database and
		// then in an API response -- see acceptComposeCapability below, which does the same for the
		// same reason.
		DockerRootDir: sanitizeReportedPath(disk.DockerRootDir),
		CollectedAt:   telemetryCollectedAt(disk.CollectedAt).Format(time.RFC3339),
	}

	// NULL rather than 0 when the reading could not be taken: 0 total renders as a disk of no size
	// and 0 used as an empty one, and both are claims about a host nobody measured.
	if disk.Available {
		params.DiskTotalBytes = nullInt64(disk.TotalBytes)
		params.DiskUsedBytes = nullInt64(disk.UsedBytes)
	}

	// The two halves are independent: the engine can answer when the mount cannot, and the reverse.
	// An absent answer stays NULL rather than becoming a measured zero, which would claim a prune
	// would free nothing on a host nobody asked.
	if disk.Reclaimable != nil {
		params.ReclaimableBytes = nullInt64(disk.Reclaimable.Total())
		params.ImagesReclaimableBytes = nullInt64(disk.Reclaimable.Images)
		params.ContainersReclaimableBytes = nullInt64(disk.Reclaimable.Containers)
		params.VolumesReclaimableBytes = nullInt64(disk.Reclaimable.Volumes)
		params.BuildCacheReclaimableBytes = nullInt64(disk.Reclaimable.BuildCache)
	}

	// The agent repeats its last sample on every heartbeat until it takes the next one, and this row
	// has no other writer, so a row identical to the last one written would change nothing.
	if sess.lastTelemetry != nil && *sess.lastTelemetry == *params {
		return
	}

	err := hub.queries.UpsertAgentTelemetry(ctx, params)
	if err != nil {
		sess.lastTelemetry = nil

		logger.L().Warn("persist agent telemetry",
			slog.String("agent_id", sess.agentID),
			slog.String("err", err.Error()),
		)

		return
	}

	sess.lastTelemetry = params
}

// nullInt64 wraps a measured figure. Every caller here has a number it actually measured, so the
// value is always valid -- the NULLs in this table come from not calling it at all.
func nullInt64(value int64) sql.NullInt64 {
	return sql.NullInt64{Int64: value, Valid: true}
}

// maxReportedPathBytes bounds a path an agent reports. Long enough for any real filesystem path and
// short enough that a malformed or hostile report cannot bloat the row it lands in.
const maxReportedPathBytes = 512

// sanitizeReportedPath bounds and cleans a path reported by an agent.
//
// The value is operator-controlled input from a separate program that lands in the database and then
// in an API response, which is the same reason composecap.Sanitize exists for capability strings.
// Control characters are dropped rather than escaped: a path is displayed, and a display string with
// an embedded newline or terminal escape is not a path.
func sanitizeReportedPath(path string) string {
	cleaned := strings.Map(func(r rune) rune {
		if r == utf8.RuneError || unicode.IsControl(r) {
			return -1
		}

		return r
	}, path)

	if len(cleaned) > maxReportedPathBytes {
		// Cut on a rune boundary so what is stored is still valid UTF-8.
		cut := maxReportedPathBytes
		for cut > 0 && !utf8.RuneStart(cleaned[cut]) {
			cut--
		}

		cleaned = cleaned[:cut]
	}

	return cleaned
}

// maxTelemetryClockSkew is how far ahead of the controller an agent's sample time may be before it
// is treated as unusable. Clocks in a cluster are never identical, so a small lead is normal.
const maxTelemetryClockSkew = 5 * time.Minute

// telemetryCollectedAt is when the sample was taken, as far as the controller is willing to believe.
//
// A missing timestamp would persist as year 1 and a future-dated one would make the reading look
// permanently fresh -- the reading's whole purpose is that a consumer can tell how old it is, so a
// time that cannot be true is replaced with the moment it arrived rather than stored as given.
func telemetryCollectedAt(reported time.Time) time.Time {
	now := time.Now().UTC()

	if reported.IsZero() || reported.After(now.Add(maxTelemetryClockSkew)) {
		return now
	}

	return reported.UTC()
}

// acceptComposeCapability persists one capability report against the session that sent it.
//
// An absent report is not an absence of capability and is never written as one: it means this agent
// has not reported yet, which the stored NULL already says. Only a report this build understands is
// accepted -- Sanitize refuses a schema version from the future rather than reinterpreting it -- and
// what is stored is the sanitized form, since every string in it is operator-controlled input from
// a separate program and it lands in the database and then in an API response.
func (hub *Hub) acceptComposeCapability(
	ctx context.Context,
	sess *session,
	reported *wire.ComposeCapability,
) {
	if reported == nil {
		return
	}

	capability, ok := composecap.Sanitize(reported)
	if !ok {
		logger.L().Warn("compose capability report rejected",
			slog.String("agent_id", sess.agentID),
			slog.Int("version", reported.Version),
		)

		return
	}

	// A message from a session that has already been replaced must not resurrect capability the
	// reconnect just cleared -- the same fencing the inventory snapshot and node binding paths use.
	if !hub.isCurrentSession(sess) {
		return
	}

	encoded, err := json.Marshal(capability)
	if err != nil {
		logger.L().Warn("encode compose capability",
			slog.String("agent_id", sess.agentID),
			slog.String("err", err.Error()),
		)

		return
	}

	// Nothing else writes this row while the session lives: the connect-time clear ran before the
	// guard was first set, and the disconnect and revoke clears end the session. So an identical
	// report would rewrite the row with only a newer compose_capability_at, which nothing reads.
	if bytes.Equal(sess.lastCapability, encoded) {
		return
	}

	err = hub.queries.UpdateAgentComposeCapability(ctx, &db.UpdateAgentComposeCapabilityParams{
		AgentID:        sess.agentID,
		SessionID:      sess.sessionID,
		CapabilityJSON: string(encoded),
		CLIVersion:     capability.CLIVersion,
		ReportedAt:     time.Now().UTC(),
	})
	if err != nil {
		sess.lastCapability = nil

		logger.L().Warn("persist compose capability",
			slog.String("agent_id", sess.agentID),
			slog.String("err", err.Error()),
		)

		return
	}

	sess.lastCapability = encoded
}

// handleComposeDeclarations records one whole declared project set against the session that sent it.
//
// The envelope carries no agent and no session, and that is deliberate: both are taken from the
// authenticated connection here. An agent that could name either could overwrite another agent's
// declarations, or resurrect a set from a session that has already been replaced.
//
// Errors are logged rather than returned. A malformed or superseded snapshot is not a reason to
// drop a session -- what it costs is one refresh of one agent's declarations, and the next
// publication is minutes away.
func (hub *Hub) handleComposeDeclarations(ctx context.Context, sess *session, env *wire.Envelope) {
	var reported wire.ComposeProjectsSnapshot

	jsonErr := json.Unmarshal(env.Payload, &reported)
	if jsonErr != nil {
		logger.L().Warn("compose declarations unmarshal",
			slog.String("agent_id", sess.agentID),
			slog.String("err", jsonErr.Error()),
		)

		return
	}

	snapshot, ok := composedecl.Sanitize(&reported)
	if !ok {
		// A schema version this build does not understand is refused rather than reinterpreted:
		// guessing at a newer agent's meaning would silently change which resources are reported as
		// in use, which is the one thing this data exists to get right.
		logger.L().Warn("compose declarations rejected",
			slog.String("agent_id", sess.agentID),
			slog.Int("version", reported.Version),
		)

		return
	}

	// Fenced on the live session, like every other agent-reported fact: a message from a connection
	// that has already been replaced must not overwrite what the current one said.
	if !hub.isCurrentSession(sess) {
		return
	}

	projects := make([]db.ComposeProjectDeclaration, 0, len(snapshot.Projects))
	for idx := range snapshot.Projects {
		projects = append(projects, db.ComposeProjectDeclaration{
			AgentID:     sess.agentID,
			Project:     snapshot.Projects[idx].Project,
			Services:    snapshot.Projects[idx].Services,
			NetworkKeys: snapshot.Projects[idx].NetworkKeys,
			VolumeKeys:  snapshot.Projects[idx].VolumeKeys,
		})
	}

	now := time.Now().UTC()

	applied, err := hub.queries.ApplyComposeDeclarations(ctx, &db.ComposeDeclarationSnapshot{
		AgentID:          sess.agentID,
		SessionID:        sess.sessionID,
		Generation:       snapshot.Generation,
		Complete:         snapshot.Complete,
		IncompleteReason: snapshot.IncompleteReason,
		CollectedAt:      snapshot.CollectedAt.UTC().Format(time.RFC3339Nano),
		Projects:         projects,
	}, now.Format(time.RFC3339Nano))
	if err != nil {
		logger.L().Warn("persist compose declarations",
			slog.String("agent_id", sess.agentID),
			slog.String("err", err.Error()),
		)

		return
	}

	if !applied {
		// Superseded within its own session: a snapshot that arrived out of order would otherwise
		// resurrect a project set the agent has already replaced.
		logger.L().Debug("compose declarations superseded",
			slog.String("agent_id", sess.agentID),
			slog.Int64("generation", snapshot.Generation),
		)
	}
}

// handleHello processes a hello envelope: applies the agent's Docker health, refreshes its engine
// metadata, and derives/applies its node binding. Errors are logged and swallowed (matching the
// pre-existing behavior for engine-info updates) rather than propagated, since a malformed or
// partially-processable Hello must not disconnect the session.
func (hub *Hub) handleHello(ctx context.Context, sess *session, env *wire.Envelope) {
	var hello wire.HelloPayload

	jsonErr := json.Unmarshal(env.Payload, &hello)
	if jsonErr != nil {
		return
	}

	hub.updateDockerHealth(ctx, sess, hello.DockerAvailable, hello.DockerError)

	// Kept on the session as well as in the database because the ping loop reads it on every probe
	// and must not go to SQLite to find out whether this peer speaks pong. Order matters: the
	// version must be visible before the session counts as having said hello, or a probe landing
	// between the two stores would read "hello seen, version 0" and skip a v0.7 agent.
	sess.protocolVersion.Store(int64(hello.ProtocolVersion))
	sess.helloSeen.Store(true)

	// What the agent says about itself, not what it omits: an agent that never sends a capability
	// report is unsupported if this says so, and merely not-yet-reported if it does not.
	protocolErr := hub.queries.SetAgentProtocolVersion(ctx, sess.agentID, hello.ProtocolVersion)
	if protocolErr != nil {
		logger.L().Warn("set agent protocol version",
			slog.String("agent_id", sess.agentID),
			slog.String("err", protocolErr.Error()),
		)
	}

	// The build the agent says it is, written on every hello, an empty one included: an agent
	// downgraded to a build that does not report a version must not keep the one it was upgraded
	// away from.
	versionErr := hub.queries.SetAgentVersion(ctx, sess.agentID, agentVersionOf(&hello))
	if versionErr != nil {
		logger.L().Warn("set agent version",
			slog.String("agent_id", sess.agentID),
			slog.String("err", versionErr.Error()),
		)
	}

	// The name an operator sees, set once from the host's own and never overwritten here: a hello
	// after a rename must not undo a name someone chose. There is no endpoint to choose one yet —
	// the admin CLI that would carry it is out of scope for v0.7 (data-model.md).
	if hello.Hostname != "" {
		nameErr := hub.queries.SetAgentDisplayNameIfEmpty(ctx, sess.agentID, hello.Hostname)
		if nameErr != nil {
			logger.L().Warn("set agent display name",
				slog.String("agent_id", sess.agentID),
				slog.String("err", nameErr.Error()),
			)
		}
	}

	if hello.DockerAvailable && hello.EngineVersion != "" {
		infoErr := hub.queries.UpdateAgentEngineInfo(ctx, &db.UpdateAgentEngineInfoParams{
			AgentID:       sess.agentID,
			Hostname:      hello.Hostname,
			OS:            hello.OS,
			Arch:          hello.Arch,
			EngineVersion: hello.EngineVersion,
			SwarmRole:     hello.SwarmRole,
		})
		if infoErr != nil {
			logger.L().Warn("update agent engine info",
				slog.String("agent_id", sess.agentID),
				slog.String("err", infoErr.Error()),
			)
		}
	}

	bindState, bindNodeID := deriveHelloNodeBindingState(&hello)
	hub.bindAgentNode(ctx, sess, bindState, bindNodeID)
}

// maxAgentVersionLen bounds the version string an agent can make the controller store and show. A
// build version is a tag or a commit, far shorter than this.
const maxAgentVersionLen = 128

// agentVersionOf is the version the hello reports, cut to maxAgentVersionLen.
func agentVersionOf(hello *wire.HelloPayload) string {
	if len(hello.Version) > maxAgentVersionLen {
		return hello.Version[:maxAgentVersionLen]
	}

	return hello.Version
}

// updateDockerHealth flips the agent status between "online" and "degraded" based
// on whether the agent's local Docker daemon is reachable. The status change is
// persisted to the DB and published on the event bus so the frontend banner updates.
// It is a no-op when the derived status has not changed since the last call for
// this session, preventing redundant DB writes and SSE events on each heartbeat.
//
// The Docker error is stored with URL userinfo redacted. The agent's error text embeds its
// DOCKER_HOST verbatim, and a tcp://user:password@host DOCKER_HOST would otherwise put those
// credentials into agents.last_error and every API response that reads it.
func (hub *Hub) updateDockerHealth(
	ctx context.Context,
	sess *session,
	available bool,
	dockerErr string,
) {
	status := "online"
	if !available {
		status = "degraded"
	}

	if sess.lastDockerStatus == status {
		return
	}

	sess.lastDockerStatus = status

	err := hub.queries.UpdateAgentStatus(ctx, db.UpdateAgentStatusParams{
		AgentID:   sess.agentID,
		Status:    status,
		LastError: redact.Credentials(dockerErr),
	})
	if err != nil {
		logger.L().Warn("update agent docker health",
			slog.String("agent_id", sess.agentID),
			slog.String("status", status),
			slog.String("err", err.Error()),
		)
	}

	hub.publishAgentStatus(sess.agentID, status)
}

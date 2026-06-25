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

// Package imagecheck provides a controller-side engine that resolves remote image
// digests and computes the update state for each tracked Swarm service.
package imagecheck

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/registry"
)

// Update-state vocabulary — mirrors the UpdateBadge.vue state set in the frontend.
const (
	StateCurrent         = "current"
	StateUpdateAvailable = "update-available"
	StateMajorAvailable  = "major-available"
	StatePinned          = "pinned"
	StateMonitor         = "monitor"
	StateAuthFailed      = "auth-failed"
)

const (
	defaultPlatformOS   = "linux"
	defaultPlatformArch = "amd64"
	checkConcurrency    = 4
)

// Result is the outcome of checking one service's image.
type Result struct {
	ServiceID     string
	ServiceName   string
	ImageRef      string
	Platform      string
	UpdateState   string
	PolicySource  string
	RemoteDigest  string
	IndexDigest   string
	FailureClass  string
	FailureDetail string
	CheckedAt     time.Time
}

// Summary aggregates the results of a CheckAll sweep.
type Summary struct {
	Checked         int
	Current         int
	UpdateAvailable int
	AuthFailed      int
	Pinned          int
	Monitor         int
	Results         []Result
}

// Engine resolves remote image digests and computes update states for Swarm services.
type Engine struct {
	queries  *db.Queries
	registry registry.Client
	bus      *eventbus.Bus
}

// New creates an Engine.
func New(queries *db.Queries, regClient registry.Client, bus *eventbus.Bus) *Engine {
	return &Engine{
		queries:  queries,
		registry: regClient,
		bus:      bus,
	}
}

// CheckAll checks every tracked service concurrently and returns an aggregate summary.
// Individual registry failures are captured in Result.FailureClass and do not abort the sweep.
func (eng *Engine) CheckAll(ctx context.Context) (Summary, error) {
	svcs, err := eng.queries.ListServices(ctx)
	if err != nil {
		return Summary{}, fmt.Errorf("list services: %w", err)
	}

	results := make([]Result, len(svcs))

	grp, gCtx := errgroup.WithContext(ctx)
	grp.SetLimit(checkConcurrency)

	for idx := range svcs {
		svcIdx := idx

		grp.Go(func() error {
			res, checkErr := eng.Check(gCtx, &svcs[svcIdx])
			results[svcIdx] = res

			if checkErr != nil {
				logger.L().Warn("image check failed",
					slog.String("service", svcs[svcIdx].ServiceID),
					slog.String("err", checkErr.Error()))
			}

			return nil
		})
	}

	waitErr := grp.Wait()
	if waitErr != nil {
		return Summary{}, fmt.Errorf("wait for check group: %w", waitErr)
	}

	sum := Summary{Checked: len(results), Results: results}

	for idx := range results {
		switch results[idx].UpdateState {
		case StateCurrent:
			sum.Current++
		case StateUpdateAvailable:
			sum.UpdateAvailable++
		case StateAuthFailed:
			sum.AuthFailed++
		case StatePinned:
			sum.Pinned++
		case StateMonitor:
			sum.Monitor++
		}
	}

	return sum, nil
}

// Check resolves the remote digest for one service and computes its update state.
// Registry errors are recorded in Result.FailureClass; the returned error covers
// infrastructure failures (e.g., DB unavailable, unparseable image ref).
func (eng *Engine) Check(ctx context.Context, svc *db.Service) (Result, error) {
	result := Result{
		ServiceID:   svc.ServiceID,
		ServiceName: svc.Name,
		ImageRef:    svc.ImageRef,
		CheckedAt:   time.Now().UTC(),
	}

	ref, err := image.Parse(svc.ImageRef)
	if err != nil {
		return result, fmt.Errorf("parse image ref %q: %w", svc.ImageRef, err)
	}

	lblMap := parseLabels(svc.Labels)
	policy := labels.Read(lblMap, labels.Defaults{})
	result.PolicySource = string(policy.UpdateSource)

	if image.IsDigestPinned(ref) || image.IsSemverPinned(ref) {
		result.UpdateState = StatePinned
		eng.persistCheck(ctx, &result, defaultPlatformOS+"/"+defaultPlatformArch)

		return result, nil
	}

	if policy.Update == labels.UpdateDisabled {
		result.UpdateState = StateMonitor
		eng.persistCheck(ctx, &result, defaultPlatformOS+"/"+defaultPlatformArch)

		return result, nil
	}

	platform, inferErr := eng.inferPlatform(ctx, svc.ServiceID)
	if inferErr != nil {
		logger.L().Warn("platform inference failed; using default",
			slog.String("service", svc.ServiceID),
			slog.String("err", inferErr.Error()))

		platform = registry.Platform{OS: defaultPlatformOS, Arch: defaultPlatformArch}
	}

	result.Platform = platform.String()

	remote, resolveErr := eng.registry.ResolveDigest(ctx, ref, platform)
	if resolveErr != nil {
		result.FailureClass = classifyFailure(resolveErr)
		result.FailureDetail = resolveErr.Error()
		result.UpdateState = StateAuthFailed
		eng.persistCheck(ctx, &result, platform.String())
		eng.bus.Publish(eventbus.Event{
			Type:    eventbus.EventImageCheckCompleted,
			Payload: result,
		})

		return result, nil
	}

	result.RemoteDigest = remote.Digest
	result.IndexDigest = remote.IndexDigest

	result.UpdateState = computeState(svc, &policy, remote.Digest)

	eng.persistCheck(ctx, &result, platform.String())
	eng.bus.Publish(eventbus.Event{
		Type:    eventbus.EventImageCheckCompleted,
		Payload: result,
	})

	return result, nil
}

func computeState(svc *db.Service, policy *labels.Policy, remoteDigest string) string {
	if policy.Update == labels.UpdateMonitorOnly {
		return StateMonitor
	}

	running := svc.ImageDigest.String

	if running != "" && running == remoteDigest {
		return StateCurrent
	}

	return StateUpdateAvailable
}

func (eng *Engine) inferPlatform(ctx context.Context, serviceID string) (registry.Platform, error) {
	tasks, err := eng.queries.ListCurrentTasksByService(ctx, serviceID)
	if err != nil {
		return registry.Platform{}, fmt.Errorf("list tasks for service %q: %w", serviceID, err)
	}

	for idx := range tasks {
		nodeID := tasks[idx].NodeID

		if !nodeID.Valid || nodeID.String == "" {
			continue
		}

		node, nodeErr := eng.queries.GetNodeByID(ctx, nodeID.String)
		if nodeErr != nil {
			continue
		}

		if node.OS != "" && node.Arch != "" {
			return registry.Platform{OS: node.OS, Arch: node.Arch}, nil
		}
	}

	return registry.Platform{}, fmt.Errorf( //nolint:err113 // dynamic service ID; no static sentinel needed here
		"no running tasks with node platform data for service %q",
		serviceID,
	)
}

func (eng *Engine) persistCheck(ctx context.Context, result *Result, platform string) {
	nowUnix := result.CheckedAt.Unix()

	params := &db.UpsertImageCheckParams{
		ImageRef:    result.ImageRef,
		Platform:    platform,
		LastCheckAt: nowUnix,
	}

	if result.RemoteDigest != "" {
		params.RemoteDigest = sql.NullString{String: result.RemoteDigest, Valid: true}
		params.LastSuccessAt = sql.NullInt64{Int64: nowUnix, Valid: true}
	}

	if result.IndexDigest != "" {
		params.IndexDigest = sql.NullString{String: result.IndexDigest, Valid: true}
	}

	if result.FailureClass != "" {
		params.FailureClass = sql.NullString{String: result.FailureClass, Valid: true}
		params.FailureDetail = sql.NullString{String: result.FailureDetail, Valid: true}
	}

	upsertErr := eng.queries.UpsertImageCheck(ctx, params)
	if upsertErr != nil {
		logger.L().Warn("persist image check failed",
			slog.String("image", result.ImageRef),
			slog.String("err", upsertErr.Error()))
	}
}

func parseLabels(raw sql.NullString) map[string]string {
	if !raw.Valid || raw.String == "" {
		return nil
	}

	var lblMap map[string]string

	jsonErr := json.Unmarshal([]byte(raw.String), &lblMap)
	if jsonErr != nil {
		return nil
	}

	return lblMap
}

func classifyFailure(err error) string {
	switch {
	case errors.Is(err, registry.ErrAuthFailed):
		return "auth"
	case errors.Is(err, registry.ErrForbidden):
		return "forbidden"
	case errors.Is(err, registry.ErrNotFound):
		return "not_found"
	case errors.Is(err, registry.ErrRateLimited):
		return "rate_limited"
	case errors.Is(err, registry.ErrTLS):
		return "tls"
	case errors.Is(err, registry.ErrManifestMismatch):
		return "manifest_mismatch"
	default:
		return "transport"
	}
}

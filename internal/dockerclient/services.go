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

package dockerclient

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/docker/docker/api/types/swarm"
)

const labelStackNamespace = "com.docker.stack.namespace"

// ServiceInfo holds Swarm service facts. Manager-only; calling on a worker returns an error.
type ServiceInfo struct {
	ServiceID        string
	Name             string
	Mode             string // "replicated", "global", "replicated_job", "global_job"
	ReplicasDesired  int64
	ReplicasRunning  int64
	ImageRef         string
	ImageDigest      string
	DeclaredImageRef string // raw TaskTemplate.ContainerSpec.Image, e.g. nginx:1.27@sha256:…
	Stack            string
	Ports            []string
	Labels           map[string]string
	CollectedAt      string // RFC 3339 UTC
	Version          int64  // Swarm's own raft object version (Meta.Version.Index) — a
	// clock-independent, monotonically increasing sequence per object, used instead of
	// collected_at to order writes across managers whose wall clocks may be skewed or whose
	// snapshots landed within the same second (see UpsertService's guard).

	// Update/rollback forensics (§7.3.1). UpdateState mirrors Docker's own
	// swarm.UpdateStatus.State — "" when no update is in progress or has ever run;
	// otherwise one of updating/paused/completed/rollback_started/rollback_paused/
	// rollback_completed.
	UpdateState       string
	UpdateMessage     string
	UpdateStartedAt   string // RFC 3339 UTC; "" = unknown/not started
	UpdateCompletedAt string // RFC 3339 UTC; "" = unknown/not completed
	PreviousImageRef  string // svc.PreviousSpec's declared image, "" if there was no prior spec
}

// ListServices returns all Swarm services. Manager-only.
func (cli *Client) ListServices(ctx context.Context) ([]ServiceInfo, error) {
	services, err := cli.docker.ServiceList(ctx, swarm.ServiceListOptions{Status: true})
	if err != nil {
		return nil, fmt.Errorf("service list: %w", err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	result := make([]ServiceInfo, 0, len(services))

	for idx := range services {
		result = append(result, serviceInfoFromSwarm(&services[idx], now))
	}

	return result, nil
}

func serviceInfoFromSwarm(svc *swarm.Service, collectedAt string) ServiceInfo {
	mode, desired := resolveServiceMode(svc)

	running := int64(0)

	if svc.ServiceStatus != nil {
		runningTasks := svc.ServiceStatus.RunningTasks
		running = int64(runningTasks) //nolint:gosec // replica count safely fits int64
	}

	imageRef, imageDigest := resolveServiceImage(svc)

	declaredImageRef := ""
	if svc.Spec.TaskTemplate.ContainerSpec != nil {
		declaredImageRef = svc.Spec.TaskTemplate.ContainerSpec.Image
	}

	updateState, updateMsg, updateStarted, updateCompleted := resolveServiceUpdateStatus(svc)

	return ServiceInfo{
		ServiceID:         svc.ID,
		Name:              svc.Spec.Name,
		Mode:              mode,
		ReplicasDesired:   desired,
		ReplicasRunning:   running,
		ImageRef:          imageRef,
		ImageDigest:       imageDigest,
		DeclaredImageRef:  declaredImageRef,
		Stack:             svc.Spec.Labels[labelStackNamespace],
		Ports:             formatServicePorts(svc.Endpoint.Ports),
		Labels:            svc.Spec.Labels,
		CollectedAt:       collectedAt,
		Version:           int64(svc.Version.Index), //nolint:gosec // raft index fits int64
		UpdateState:       updateState,
		UpdateMessage:     updateMsg,
		UpdateStartedAt:   updateStarted,
		UpdateCompletedAt: updateCompleted,
		PreviousImageRef:  resolveServicePreviousImage(svc),
	}
}

// resolveServiceUpdateStatus extracts Docker's own rollout state for the update/rollback
// forensic panel (§7.3.1). Returns all-empty when the service has never been updated
// (UpdateStatus is nil until the first `docker service update`).
func resolveServiceUpdateStatus(
	svc *swarm.Service,
) (state, message, startedAt, completedAt string) {
	if svc.UpdateStatus == nil {
		return "", "", "", ""
	}

	return string(svc.UpdateStatus.State),
		svc.UpdateStatus.Message,
		formatSwarmTime(svc.UpdateStatus.StartedAt),
		formatSwarmTime(svc.UpdateStatus.CompletedAt)
}

// resolveServicePreviousImage returns the image declared by the service's previous spec, if
// any — explains what was running before the most recent update/rollback.
func resolveServicePreviousImage(svc *swarm.Service) string {
	if svc.PreviousSpec == nil || svc.PreviousSpec.TaskTemplate.ContainerSpec == nil {
		return ""
	}

	return svc.PreviousSpec.TaskTemplate.ContainerSpec.Image
}

func formatSwarmTime(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}

	return t.UTC().Format(time.RFC3339)
}

func resolveServiceMode(svc *swarm.Service) (mode string, desired int64) {
	switch {
	case svc.Spec.Mode.Replicated != nil:
		mode = "replicated"

		if svc.Spec.Mode.Replicated.Replicas != nil {
			replicas := *svc.Spec.Mode.Replicated.Replicas
			desired = int64(replicas) //nolint:gosec // replica count safely fits int64
		}
	case svc.Spec.Mode.Global != nil:
		mode = "global"
	case svc.Spec.Mode.ReplicatedJob != nil:
		mode = "replicated_job"

		if svc.Spec.Mode.ReplicatedJob.TotalCompletions != nil {
			completions := *svc.Spec.Mode.ReplicatedJob.TotalCompletions
			desired = int64(completions) //nolint:gosec // completion count safely fits int64
		}
	case svc.Spec.Mode.GlobalJob != nil:
		mode = "global_job"
	default:
		mode = "unknown"
	}

	return mode, desired
}

func resolveServiceImage(svc *swarm.Service) (imageRef, imageDigest string) {
	if svc.Spec.TaskTemplate.ContainerSpec == nil {
		return "", ""
	}

	image := svc.Spec.TaskTemplate.ContainerSpec.Image
	if parts := strings.SplitN(image, "@", 2); len(parts) == 2 {
		return parts[0], parts[1]
	}

	return image, ""
}

func formatServicePorts(ports []swarm.PortConfig) []string {
	if len(ports) == 0 {
		return nil
	}

	result := make([]string, 0, len(ports))

	for idx := range ports {
		p := &ports[idx]
		result = append(result, fmt.Sprintf("%d:%d/%s", p.PublishedPort, p.TargetPort, p.Protocol))
	}

	return result
}

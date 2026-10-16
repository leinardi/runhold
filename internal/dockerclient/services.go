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

	"github.com/moby/moby/api/types/swarm"

	"github.com/leinardi/runhold/internal/stacklabels"
)

// ServiceInfo holds Swarm service facts. Manager-only; calling on a worker returns an error.
type ServiceInfo struct {
	ServiceID        string
	Name             string
	Mode             string // "replicated", "global", "replicated-job", "global-job" — the API enum, stored verbatim
	ReplicasDesired  int64
	ReplicasRunning  int64
	ImageRef         string
	ImageDigest      string
	DeclaredImageRef string // raw TaskTemplate.ContainerSpec.Image, e.g. nginx:1.27@sha256:…
	Stack            string
	Ports            []string
	Labels           map[string]string
	CollectedAt      string // RFC 3339 UTC
	CreatedAt        string // RFC 3339 UTC; "" = unknown. Swarm's Meta.CreatedAt, never the collection time.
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

	// Sanitized references to the cluster-wide objects this service consumes — identity only,
	// never values and never environment. They are the declared half of the v0.6 consumer
	// projection, and for configs and secrets they are the *only* source: Docker config and secret
	// objects are Swarm-only, so a service's references are the complete answer to "what is using
	// this config/secret", scaled-to-zero services included.
	//
	// This deliberately does not ship the service spec. internal/api/services/actions.go already
	// notes a spec may reference secrets, and moving the whole spec across the wire to reach three
	// identity lists would transport far more than the projection needs.
	NetworkRefs []ObjectRef
	ConfigRefs  []ObjectRef
	SecretRefs  []ObjectRef
}

// ListServices returns all Swarm services. Manager-only.
func (cli *Client) ListServices(ctx context.Context) ([]ServiceInfo, error) {
	// Raw rather than through the SDK's ServiceList, and still one request: see servicelist.go.
	services, err := cli.rawServiceList(ctx)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC().Format(time.RFC3339)
	result := make([]ServiceInfo, 0, len(services))

	for idx := range services {
		result = append(
			result,
			serviceInfoFromSwarm(&services[idx].service, services[idx].legacyTargets, now),
		)
	}

	return result, nil
}

// serviceInfoFromSwarm projects one service. legacyTargets are its deprecated top-level
// Spec.Networks targets, which swarm.Service cannot carry -- see rawService.
func serviceInfoFromSwarm(
	svc *swarm.Service,
	legacyTargets []string,
	collectedAt string,
) ServiceInfo {
	mode, desired := resolveServiceMode(svc)

	running := int64(0)

	if svc.ServiceStatus != nil {
		running = taskCount(svc.ServiceStatus.RunningTasks)

		// A global service declares no count — Swarm runs one task on every eligible node — so
		// the daemon's own desired task count is the only answer there is. A replicated service
		// keeps its spec's count, which DesiredTasks agrees with: the spec is what was declared.
		if svc.Spec.Mode.Global != nil || svc.Spec.Mode.GlobalJob != nil {
			desired = taskCount(svc.ServiceStatus.DesiredTasks)
		}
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
		Stack:             svc.Spec.Labels[stacklabels.Namespace],
		Ports:             formatServicePorts(svc.Endpoint.Ports),
		Labels:            svc.Spec.Labels,
		CollectedAt:       collectedAt,
		CreatedAt:         formatSwarmTime(&svc.CreatedAt),
		Version:           int64(svc.Version.Index), //nolint:gosec // raft index fits int64
		UpdateState:       updateState,
		UpdateMessage:     updateMsg,
		UpdateStartedAt:   updateStarted,
		UpdateCompletedAt: updateCompleted,
		PreviousImageRef:  resolveServicePreviousImage(svc),
		NetworkRefs:       resolveServiceNetworkRefs(svc, legacyTargets),
		ConfigRefs:        resolveServiceConfigRefs(svc),
		SecretRefs:        resolveServiceSecretRefs(svc),
	}
}

// resolveServiceNetworkRefs collects every network this service is attached to, from all three
// places Docker exposes them, without guessing what an ambiguous string means.
//
// A service declares its networks as a `Target` that may be either a network ID or a network name
// — whichever the operator typed. Docker resolves those into `Endpoint.VirtualIPs`, whose
// `NetworkID` is always a real ID, so a target matching a known VirtualIP ID is definitely an ID.
// A target that does NOT match one is reported as an unresolved ObjectRef.Target, not as a name:
// VirtualIP presence cannot rule an ID out, because a service with `endpoint_mode: dnsrr` has no
// VirtualIPs at all, and its perfectly valid ID targets would then be recorded as names matching
// no network — which the consumer projection reads as "this network is unused". The controller
// resolves a Target against the `networks` table, matching either column.
//
// All three sources are unioned because none is complete on its own. `Spec.TaskTemplate.Networks`
// is the current location; `Spec.Networks` is the deprecated top-level form still present on
// services created by older clients; and `Endpoint.VirtualIPs` additionally covers networks Docker
// attached without a declaration of its own — the ingress network of a service that publishes
// ports being the everyday case, and it is genuinely in use.
//
// The SDK's swarm.ServiceSpec no longer has the deprecated field, so its targets arrive separately
// as legacyTargets, read from the same response (rawService): the current spec's, and the previous
// spec's under the same rollout gate specsInUse applies.
//
// Returns a non-nil empty slice when the service references no network at all. That distinction is
// load-bearing: nil means "this agent does not report the field" and preserves whatever was stored
// before, so returning nil here would make a service's last network detachment invisible forever.
func resolveServiceNetworkRefs(svc *swarm.Service, legacyTargets []string) []ObjectRef {
	knownIDs := make(map[string]bool, len(svc.Endpoint.VirtualIPs))
	for idx := range svc.Endpoint.VirtualIPs {
		if id := svc.Endpoint.VirtualIPs[idx].NetworkID; id != "" {
			knownIDs[id] = true
		}
	}

	refs := make([]ObjectRef, 0, len(knownIDs))
	seenIDs := make(map[string]bool, len(knownIDs))
	seenTargets := make(map[string]bool)

	var declared []string

	for _, spec := range specsInUse(svc) {
		for idx := range spec.TaskTemplate.Networks {
			declared = append(declared, spec.TaskTemplate.Networks[idx].Target)
		}
	}

	// The deprecated top-level targets are read on purpose: services created by older clients
	// still populate that field instead of TaskTemplate.Networks, and skipping it would drop real
	// attachments and let a network look unused.
	declared = append(declared, legacyTargets...)

	for _, target := range declared {
		if target == "" {
			continue
		}

		if knownIDs[target] {
			if !seenIDs[target] {
				seenIDs[target] = true

				refs = append(refs, ObjectRef{ID: target})
			}

			continue
		}

		if !seenTargets[target] {
			seenTargets[target] = true

			refs = append(refs, ObjectRef{Target: target})
		}
	}

	// Attachments Docker made that no declaration named, in Endpoint order (already stable).
	for idx := range svc.Endpoint.VirtualIPs {
		networkID := svc.Endpoint.VirtualIPs[idx].NetworkID
		if networkID == "" || seenIDs[networkID] {
			continue
		}

		seenIDs[networkID] = true

		refs = append(refs, ObjectRef{ID: networkID})
	}

	return refs
}

// resolveServiceConfigRefs collects the Swarm configs this service mounts — IDs and names only.
// The reference's File target (mount path, uid/gid, mode) and Runtime target are not collected:
// they say how the config is delivered, not which config is in use, and the projection only asks
// the latter.
//
// Never nil, for the reason given on resolveServiceNetworkRefs: an empty list is the positive claim
// "this service mounts no config", and only that claim can retire a config's last consumer.
func resolveServiceConfigRefs(svc *swarm.Service) []ObjectRef {
	refs := []ObjectRef{}
	seen := make(map[ObjectRef]bool)

	for _, spec := range specsInUse(svc) {
		container := spec.TaskTemplate.ContainerSpec
		if container == nil {
			continue
		}

		for _, ref := range container.Configs {
			if ref == nil {
				continue
			}

			out := ObjectRef{ID: ref.ConfigID, Name: ref.ConfigName}
			if seen[out] {
				continue
			}

			seen[out] = true

			refs = append(refs, out)
		}
	}

	return refs
}

// specsInUse returns the service specs whose references may currently be backed by running tasks:
// always the current one, and also the previous one while a rollout is still in flight.
//
// A Swarm rolling update runs old and new tasks side by side, so during `updating`, `paused`,
// `rollback_started` and `rollback_paused` a task from PreviousSpec may still be mounting a config
// or secret, or attached to a network, that the current spec no longer names. Reading Spec alone
// would report those resources as consumed by nothing — and the consumer projection would call them
// safe to remove while they are genuinely in use, which is precisely the failure the v0.6 "never
// falsely safe" invariant forbids.
//
// `completed` and `rollback_completed` are terminal: the service has converged on one spec, so the
// previous one's references are correctly retired. A nil UpdateStatus means the service has never
// been updated, so there is no previous spec to consider either.
func specsInUse(svc *swarm.Service) []*swarm.ServiceSpec {
	specs := []*swarm.ServiceSpec{&svc.Spec}

	if svc.PreviousSpec != nil && rolloutInFlight(svc) {
		specs = append(specs, svc.PreviousSpec)
	}

	return specs
}

// rolloutInFlight reports whether Docker's own update status says the service has not yet converged
// on a single spec — see specsInUse for why that matters.
func rolloutInFlight(svc *swarm.Service) bool {
	if svc.UpdateStatus == nil {
		return false
	}

	switch svc.UpdateStatus.State {
	case swarm.UpdateStateUpdating,
		swarm.UpdateStatePaused,
		swarm.UpdateStateRollbackStarted,
		swarm.UpdateStateRollbackPaused:
		return true
	case swarm.UpdateStateCompleted, swarm.UpdateStateRollbackCompleted:
		return false
	default:
		// An update state this build does not know. Docker only ever adds states to describe an
		// update's progress, so assuming convergence would be the unsafe guess: it would retire
		// the previous spec's references while tasks backing them may still be running.
		return true
	}
}

// resolveServiceSecretRefs collects the Swarm secrets this service mounts — IDs and names only.
// A secret's *value* is never read here and never could be: swarm.SecretReference carries no
// value, only identity and a file target, and the file target is dropped for the same reason as in
// resolveServiceConfigRefs. Never nil, for the same reason.
func resolveServiceSecretRefs(svc *swarm.Service) []ObjectRef {
	refs := []ObjectRef{}
	seen := make(map[ObjectRef]bool)

	for _, spec := range specsInUse(svc) {
		container := spec.TaskTemplate.ContainerSpec
		if container == nil {
			continue
		}

		for _, ref := range container.Secrets {
			if ref == nil {
				continue
			}

			out := ObjectRef{ID: ref.SecretID, Name: ref.SecretName}
			if seen[out] {
				continue
			}

			seen[out] = true

			refs = append(refs, out)
		}
	}

	return refs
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

// taskCount is a task count the daemon reports, in the column's type.
func taskCount(count uint64) int64 {
	return int64(count) //nolint:gosec // a task count safely fits int64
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
		mode = "replicated-job"

		if svc.Spec.Mode.ReplicatedJob.TotalCompletions != nil {
			completions := *svc.Spec.Mode.ReplicatedJob.TotalCompletions
			desired = int64(completions) //nolint:gosec // completion count safely fits int64
		}
	case svc.Spec.Mode.GlobalJob != nil:
		mode = "global-job"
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

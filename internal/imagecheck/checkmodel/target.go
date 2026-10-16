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

package checkmodel

import (
	"log/slog"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/registry"
	"github.com/leinardi/runhold/internal/stacklabels"
)

// TargetPlatform is one platform a target runs on, with the digest it is running there.
type TargetPlatform struct {
	Platform      registry.Platform
	RunningDigest string
}

// CheckTarget is anything whose image can be checked against a registry.
//
// An image check is about an image reference, a declared override, a label set and a platform set.
// None of those is peculiar to a Swarm service, but the engine used to be typed on one — so a
// Compose service, which has all four and no Swarm task to infer platforms from, had no way in.
// Both paths now build one of these; what differs is where the platform set comes from.
type CheckTarget struct {
	// ID identifies the target in results, events and logs. A Swarm service's is its service ID.
	ID string
	// Name is the display name carried through to the result.
	Name string
	// ImageRef is the reference the target declares.
	ImageRef string
	// RunningDigest is the digest the target is running, empty when unknown. It is the fallback
	// comparison when a platform carries no digest of its own.
	RunningDigest string
	// DeclaredRef is the spec-level declared-image override, empty when none. The
	// runhold.declared-image label still outranks it.
	DeclaredRef string
	// Labels is the target's label set as stored, read for the runhold.* update policy.
	Labels string

	// Platforms, when non-empty, is the platform set to check and is used exactly as given: the
	// target knows what it runs. Empty means the engine infers the set from the target's current
	// Swarm tasks, which only a Swarm service has.
	Platforms []TargetPlatform
	// PlatformsComplete says whether a supplied Platforms set covers everything the target runs.
	// It gates reconciliation: a set that is not the whole truth still checks and persists, but it
	// cannot be used to decide that some other platform's row is obsolete.
	PlatformsComplete bool
}

// TargetFromService builds the target for a Swarm service. Its platform set is left empty, so the
// engine infers it from the service's running tasks and the nodes hosting them.
func TargetFromService(svc *db.Service) CheckTarget {
	return CheckTarget{
		ID:            svc.ServiceID,
		Name:          svc.Name,
		ImageRef:      svc.ImageRef,
		RunningDigest: svc.ImageDigest.String,
		DeclaredRef:   serviceDeclaredRef(svc),
		Labels:        svc.Labels.String,
	}
}

// serviceDeclaredRef is the image reference a service declares.
//
// The spec's own image is the default, and for a stack service it is never what the stack file
// said: `docker stack deploy` resolves the tag and pins the digest into the spec, so every stack
// service would read as digest-pinned and never be checked. The CLI keeps what the file wrote in
// the com.docker.stack.image label, and that is the declaration — but only when it names no digest
// (a file that pins one is pinned) and names the same image the spec runs (a label that disagrees
// with the spec is not evidence about it, so the spec stands). A runhold.declared-image label still
// outranks both: DetermineResolveRefForTarget reads it first.
func serviceDeclaredRef(svc *db.Service) string {
	spec := svc.DeclaredImageRef.String

	stackImage := labels.DecodeNullJSON(svc.Labels)[stacklabels.Image]
	if stackImage == "" {
		return spec
	}

	stackRef, err := image.Parse(stackImage)
	if err != nil || stackRef.HasDigest {
		return spec
	}

	running := spec
	if running == "" {
		running = svc.ImageRef
	}

	specRef, err := image.Parse(running)
	if err != nil || image.BaseRef(specRef) != image.BaseRef(stackRef) {
		return spec
	}

	return stackImage
}

// TargetFromContainer builds the target for one container -- a Compose instance or a standalone.
//
// The platform comes from the container itself rather than from inference: a container runs on
// exactly one node, whose OS and architecture the agent collected alongside it, so there is nothing
// to infer and no task to infer it from. A container whose platform was not collected supplies no
// platform set at all — the engine then falls back to the default platform, and the set is not
// authoritative, which is what keeps reconciliation from deleting a row on a guess.
//
// The running digest is the bare form of the container's repo digest, the spelling a Swarm task and
// a registry check use, so it compares as the same image wherever it is compared.
func TargetFromContainer(cont *db.Container) CheckTarget {
	running := image.DigestOf(cont.ImageDigest.String)
	target := CheckTarget{
		ID:            cont.ContainerID,
		Name:          cont.Name,
		ImageRef:      cont.ImageRef,
		RunningDigest: running,
		Labels:        cont.Labels.String,
	}

	if cont.PlatformOS.Valid && cont.PlatformArch.Valid &&
		cont.PlatformOS.String != "" && cont.PlatformArch.String != "" {
		target.Platforms = []TargetPlatform{{
			Platform: registry.Platform{
				OS:   cont.PlatformOS.String,
				Arch: cont.PlatformArch.String,
			},
			RunningDigest: running,
		}}
		// One container is one platform, and it is the whole truth about this target — but not
		// about the image_checks rows for its reference, which a Swarm service may share. Nothing
		// reconciles from a supplied set for that reason; see checkTarget.
		target.PlatformsComplete = true
	}

	return target
}

// DetermineResolveRef picks the image reference to use for registry digest resolution.
// Priority: runhold.declared-image label > DeclaredImageRef from spec > ImageRef.
// This must be called before any pin/semver checks so that label overrides can affect
// the pin decision (e.g., a semver-pinned ImageRef with a floating declared-image label
// should still be resolved against the floating tag).
//
// Exported so API handlers reconstructing display state from cached check data (services and
// images handlers) can derive the same registry host actually used for resolution — svc.ImageRef
// alone can name the wrong host when a declared-image override points somewhere else, which would
// otherwise make a no-credential failure's host-naming message misleading.
func DetermineResolveRef(
	svc *db.Service,
	policy *labels.Policy,
	defaultRef image.Ref,
) (resolveRef image.Ref, resolvedRefStr string) {
	target := TargetFromService(svc)

	return DetermineResolveRefForTarget(&target, policy, defaultRef)
}

// DetermineResolveRefForTarget is DetermineResolveRef for any target. The precedence is the
// target's own: a runhold.declared-image label outranks a spec-level declared reference, which
// outranks what the target runs.
func DetermineResolveRefForTarget(
	target *CheckTarget,
	policy *labels.Policy,
	defaultRef image.Ref,
) (resolveRef image.Ref, resolvedRefStr string) {
	if policy.DeclaredImage != "" {
		labelRef, parseErr := image.Parse(policy.DeclaredImage)
		if parseErr == nil {
			return labelRef, policy.DeclaredImage
		}

		logger.L().
			Warn("runhold.declared-image label could not be parsed; falling back to ImageRef",
				slog.String("target", target.ID),
				slog.String("declared", policy.DeclaredImage),
				slog.String("err", parseErr.Error()))
	}

	if target.DeclaredRef != "" {
		declaredRef, parseErr := image.Parse(target.DeclaredRef)
		if parseErr == nil {
			return declaredRef, target.DeclaredRef
		}
	}

	return defaultRef, target.ImageRef
}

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

// Package imagestate derives a workload's image-policy state from its row and its latest cached
// image check.
//
// It lives outside the API handlers because two of them need the identical answer: the services
// endpoint and, since v0.6 Phase 4, the workloads projection. A second copy would be a second
// definition of "up to date", and the two would disagree the first time either was corrected —
// which is exactly the divergence the milestone's own consumer/removal packages were split out to
// avoid.
package imagestate

import (
	"encoding/json"
	"fmt"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/labels"
)

// WorstCheck picks the check row that should drive display state when a resolved reference has
// multiple platform rows: any recorded failure always outranks a success — a partial failure
// (e.g. arm64 no_credential while amd64 succeeds in the same scan) must never be hidden behind
// whichever platform happens to win an arbitrary tie-break. Among multiple failures, the most
// recently attempted wins; among multiple successes (no failure on any platform), the most
// recently succeeded wins — mirroring internal/imagecheck.Engine's own per-platform aggregation
// (statePriority / applyCheckData's bestSuccess).
func WorstCheck(checks []db.ImageCheck) *db.ImageCheck {
	var worstFailure, bestSuccess *db.ImageCheck

	for idx := range checks {
		chk := &checks[idx]

		if chk.FailureClass.Valid && chk.FailureClass.String != "" {
			if worstFailure == nil || chk.LastCheckAt > worstFailure.LastCheckAt {
				worstFailure = chk
			}

			continue
		}

		if chk.LastSuccessAt.Valid &&
			(bestSuccess == nil || chk.LastSuccessAt.Int64 > bestSuccess.LastSuccessAt.Int64) {
			bestSuccess = chk
		}
	}

	if worstFailure != nil {
		return worstFailure
	}

	return bestSuccess
}

// ResolvedImageRef reproduces the same reference the engine actually resolved and persisted
// image_checks under (engine.go DetermineResolveRef / persistCheck), so a lookup by this value
// matches the check row for this specific service rather than colliding with another service
// that happens to share the same declared ImageRef.
func ResolvedImageRef(svc *db.Service, defaults labels.Defaults) string {
	target := imagecheck.TargetFromService(svc)

	return ResolvedRefForTarget(&target, defaults)
}

// ResolvedRefForTarget is ResolvedImageRef for any check target, so a Compose workload looks its
// cached check up under the same key the engine wrote it under.
func ResolvedRefForTarget(target *imagecheck.CheckTarget, defaults labels.Defaults) string {
	parsed, _ := image.Parse(target.ImageRef)
	pol := labels.Read(decodeLabels(target.Labels), defaults)

	_, resolvedRefStr := imagecheck.DetermineResolveRefForTarget(target, &pol, parsed)

	return resolvedRefStr
}

// decodeLabels reads a stored label set. Malformed content yields no labels, which means the
// controller-wide defaults apply -- the same answer as a target carrying none.
func decodeLabels(raw string) map[string]string {
	if raw == "" {
		return nil
	}

	var lblMap map[string]string

	_ = json.Unmarshal([]byte(raw), &lblMap)

	return lblMap
}

// Derive derives (updateState, policySource) from a service row and its
// latest cached image check. Returns empty strings when state cannot be determined.
func Derive(
	svc *db.Service,
	chk *db.ImageCheck,
	release *db.ImageReleaseCheck,
	defaults labels.Defaults,
) (state, policySource, reason string) {
	target := imagecheck.TargetFromService(svc)

	return DeriveForTarget(&target, chk, release, defaults)
}

// DeriveForTarget is Derive for any check target. A Compose workload has an image reference, a
// label set and a running digest, which is everything this derivation reads -- so the answer is
// computed the same way for both kinds rather than by a second implementation that could disagree
// with the engine about what a pin is.
//
// release is the target's cached release row, or nil when release detection has not answered for
// it. It can only ever raise a settled state to major-available (see MajorAvailableOverlay); it
// never suppresses a failure, a pin classification or an available digest update, because a newer
// major is informational and those are not.
func DeriveForTarget(
	target *imagecheck.CheckTarget,
	chk *db.ImageCheck,
	release *db.ImageReleaseCheck,
	defaults labels.Defaults,
) (state, policySource, reason string) {
	state, policySource, reason = deriveUpdateState(target, chk, defaults)

	pol := labels.Read(decodeLabels(target.Labels), defaults)

	overlaid, overlaidReason, applies := MajorAvailableOverlay(state, release, &pol)
	if applies {
		return overlaid, policySource, overlaidReason
	}

	return state, policySource, reason
}

// MajorAvailableOverlay applies the D1 rule: a target that is settled on its own reference — up to
// date, monitor-only, or pinned in either sense — and whose repository publishes a newer major is
// reported as major-available.
//
// It is an overlay rather than a state of its own because the two facts are independent: the
// digest check answers whether the running tag moved, and release detection answers whether a
// different tag exists. Only the settled states are overlaid: a registry failure or an available
// digest update is the more actionable answer and must not be replaced by an informational one.
//
// A target whose release policy is off is not overlaid at all. The release row is keyed by image
// reference and shared by every target that runs it, so one target's opt-out cannot be read off
// the row — it has to be applied here, per target.
//
// It is exported because the Images tab derives its own aggregate state rather than calling
// DeriveForTarget, and D1 puts this ladder in both places. One rule with two callers, so the two
// surfaces cannot disagree about the same image.
func MajorAvailableOverlay(
	state string,
	release *db.ImageReleaseCheck,
	pol *labels.Policy,
) (overlaid, reason string, applies bool) {
	if release == nil || release.Status != imagecheck.ReleaseStatusMajorAvailable {
		return "", "", false
	}

	if pol.ReleaseCheck == labels.ReleaseCheckOff || pol.Update == labels.UpdateDisabled {
		return "", "", false
	}

	switch state {
	case imagecheck.StateCurrent,
		imagecheck.StateMonitor,
		imagecheck.StateSemverPinned,
		imagecheck.StatePinned:
	default:
		return "", "", false
	}

	return imagecheck.StateMajorAvailable, fmt.Sprintf(
		"running %s; newer major %s exists — informational; adopt via IaC",
		release.RunningTag,
		release.LatestMajor.String,
	), true
}

// deriveUpdateState is the digest-side derivation, unchanged by release detection.
func deriveUpdateState(
	target *imagecheck.CheckTarget,
	chk *db.ImageCheck,
	defaults labels.Defaults,
) (state, policySource, reason string) {
	parsed, parseErr := image.Parse(target.ImageRef)

	pol := labels.Read(decodeLabels(target.Labels), defaults)
	polSrc := string(pol.UpdateSource)

	// Pin classification must use the effective resolved reference (runhold.declared-image label
	// or DeclaredImageRef override), not the base svc.ImageRef — a pinned base reference with a
	// floating override is checked against the override (engine.go DetermineResolveRef doc), so
	// classifying off the base ref alone can call a floating, actively-checked image "pinned" and
	// hide its real state (including a recorded no-credential/auth failure) entirely.
	if parseErr == nil {
		resolveRef, _ := imagecheck.DetermineResolveRefForTarget(target, &pol, parsed)

		pinState, pinReason, isPinned := pinnedRefState(resolveRef)
		if isPinned {
			return pinState, pinPolicySource(&pol, polSrc), pinReason
		}
	}

	// runhold.update=disabled means "stop observing entirely" — a stale cached failure from
	// before the label was set must not leak through. This is the one case that legitimately
	// takes priority over a recorded failure.
	if pol.Update == labels.UpdateDisabled {
		return imagecheck.StateMonitor, polSrc, "update checks disabled by runhold.update=disabled label"
	}

	// A recorded registry failure always surfaces, even under monitor-only policy: monitor mode
	// still runs checks and depends on registry connectivity, so hiding a no-credential or
	// auth-failed check behind "monitor" is exactly the silent-degradation images.md §9.10.2
	// exists to prevent.
	if chk != nil && chk.FailureClass.Valid && chk.FailureClass.String != "" {
		return checkFailureState(target, &pol, parsed, chk.FailureClass.String, polSrc)
	}

	if pol.Update == labels.UpdateMonitorOnly {
		return imagecheck.StateMonitor, polSrc, "monitor-only policy; showing status without updating"
	}

	if chk == nil {
		return "", polSrc, ""
	}

	digestState, digestReason := checkDigestState(target, chk)

	return digestState, polSrc, digestReason
}

// pinPolicySource mirrors engine.go's Check(): a pin classification only overrides the policy
// source to "inferred" when the update policy did not come from an explicit runhold.update
// label — an explicit label's source is preserved even though pin detection itself is structural.
func pinPolicySource(pol *labels.Policy, polSrc string) string {
	if pol.UpdateSource != labels.SourceLabel {
		return string(labels.SourceInferred)
	}

	return polSrc
}

// pinnedRefState reports the digest-pinned / semver-pinned state for an already-parsed image
// reference, and whether either applied.
func pinnedRefState(parsed image.Ref) (state, reason string, ok bool) {
	if image.IsDigestPinned(parsed) {
		return imagecheck.StatePinned, "image is digest-pinned with an immutable reference", true
	}

	if image.IsSemverPinned(parsed) {
		return imagecheck.StateSemverPinned, fmt.Sprintf(
			"%q is a semver-pinned tag; same-reference digest refresh not applicable",
			parsed.Tag,
		), true
	}

	return "", "", false
}

// checkDigestState compares a successfully resolved remote digest against the service's running
// digest. Returns empty strings when the check never resolved a digest (chk.RemoteDigest unset).
func checkDigestState(target *imagecheck.CheckTarget, chk *db.ImageCheck) (state, reason string) {
	if !chk.RemoteDigest.Valid || chk.RemoteDigest.String == "" {
		return "", ""
	}

	runningDigest := target.RunningDigest

	if runningDigest != "" && runningDigest == chk.RemoteDigest.String {
		return imagecheck.StateCurrent, "running digest matches remote digest; image is up to date"
	}

	return imagecheck.StateUpdateAvailable, fmt.Sprintf(
		"%q is a floating tag; remote digest differs from running digest",
		target.ImageRef,
	)
}

// checkFailureState derives (state, policySource, reason) for a recorded registry-check
// failure. host is derived the same way the engine resolved it (declared-image override aware),
// not from the target's base image reference alone, so a no-credential reason names the registry actually checked
// rather than whatever registry the base image reference happens to parse to.
func checkFailureState(
	target *imagecheck.CheckTarget,
	pol *labels.Policy,
	parsed image.Ref,
	failureClass, policySource string,
) (state, policySourceOut, reason string) {
	resolveRef, _ := imagecheck.DetermineResolveRefForTarget(target, pol, parsed)

	return imagecheck.FailureState(
			failureClass,
		), policySource, imagecheck.FailureReason(
			failureClass,
			resolveRef.Registry,
		)
}

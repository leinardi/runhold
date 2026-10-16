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

package imagecheck

import (
	"context"
	"log/slog"
	"regexp"
	"sort"
	"strings"

	"github.com/leinardi/runhold/internal/composelabels"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/logger"
)

// containerTargets builds one target per distinct container image, platform and update policy.
//
// Deduplicated, because image_checks is keyed by (reference, platform): a project with six replicas
// of one image would otherwise write the same row six times, count six checks in the sweep summary,
// and — since the registry client caches successes but not failures — make six real attempts
// against a registry that is rate-limiting or refusing credentials, which is exactly the case where
// amplification hurts.
//
// The key is the *resolved* reference, the platform, and only the runhold.* labels, because those
// are the three things that decide what gets asked and what gets written. Every other label differs
// per container by construction — Compose stamps a container number and a config hash on each one —
// so keying on the whole label set would dedupe nothing at all.
//
// Skipped: one-off containers, which `docker compose run` leaves behind and nobody deployed, and
// containers backed by a Swarm task, which the service path already answers for — the workloads
// projection draws the same line for the same reason.
//
// A list failure yields no Compose targets rather than aborting the sweep. Half a sweep is worse
// than a Swarm-only one: the services still get checked, and the next sweep retries.
func containerTargets(
	ctx context.Context,
	queries Queries,
	defaults labels.Defaults,
) []checkmodel.CheckTarget {
	containers, err := queries.ListContainers(ctx)
	if err != nil {
		logger.L().Warn("list containers for image checks failed",
			slog.String("err", err.Error()))

		return nil
	}

	var (
		targets []checkmodel.CheckTarget
		seen    = make(map[string]bool, len(containers))
	)

	for idx := range containers {
		cont := &containers[idx]
		if !checkableContainer(cont) {
			continue
		}

		target := checkmodel.TargetFromContainer(cont)

		key := targetKey(&target, defaults)
		if seen[key] {
			continue
		}

		seen[key] = true

		targets = append(targets, target)
	}

	return targets
}

// checkableContainer reports whether a container's image is this path's to answer for.
//
// Compose instances and standalone containers both are: each declares an image reference of its
// own, and a floating tag on either can fall behind the registry. A Swarm task's container is not —
// its service already answers, and checking it here would count the same image twice — and neither
// is a `docker compose run` leftover, which is not part of what anybody deployed. The workloads
// projection draws exactly these lines, for the same reasons.
func checkableContainer(cont *db.Container) bool {
	if cont.SwarmServiceID.Valid && cont.SwarmServiceID.String != "" {
		return false
	}

	if cont.SwarmTaskID.Valid && cont.SwarmTaskID.String != "" {
		return false
	}

	if NamesNoRepository(cont) {
		return false
	}

	return !isComposeOneOff(cont)
}

// bareImageID matches a reference that is an image ID rather than a name, with or without its
// algorithm prefix and at either the short or the full length Docker prints.
var bareImageID = regexp.MustCompile(`^(sha256:)?[0-9a-f]{12,64}$`)

// NamesNoRepository reports whether a container's reference names no image anyone could pull.
//
// Docker reports the image *ID* in a container's summary whenever its image no longer resolves to a
// repository tag -- the ordinary state after a rebuild or a re-pull that untags the old image. That
// string parses, and parses badly: `sha256:<hex>` has no slash, so the reference grammar reads
// `sha256` as the repository and the hex as a tag, and normalization turns it into
// `docker.io/library/sha256:<hex>`. It is not digest-pinned either, so no policy gate stops it.
// Checking it would ask Docker Hub about a repository that does not exist, on every sweep, and then
// show the 404 as a registry failure on a container that is perfectly healthy.
//
// An image nobody can name is not a check that can succeed. Answering nothing is the honest result;
// answering with a fabricated question is a confidently wrong one. Exported for the image scan's run
// report, which still owes such a workload a line saying why it was not checked.
func NamesNoRepository(cont *db.Container) bool {
	if cont.ImageID.Valid && cont.ImageID.String != "" && cont.ImageRef == cont.ImageID.String {
		return true
	}

	return bareImageID.MatchString(cont.ImageRef)
}

// targetKey renders what makes two targets the same question.
//
// A reference that will not parse keys on itself rather than being dropped: the check then fails
// the way a service's does, with a result and a logged reason, instead of the container quietly
// vanishing from image status with nothing to tell an operator why.
func targetKey(target *checkmodel.CheckTarget, defaults labels.Defaults) string {
	parsed, err := image.Parse(target.ImageRef)
	if err != nil {
		return target.ImageRef + "\x00" + platformKey(target)
	}

	policy := labels.Read(
		labels.DecodeJSONStrict(target.Labels),
		defaults,
	)

	_, resolvedRef := checkmodel.DetermineResolveRefForTarget(target, &policy, parsed)

	return resolvedRef + "\x00" + platformKey(target) + "\x00" + policyKey(&policy)
}

// questionKey is targetKey plus the running digests: what makes two targets the same question
// *and* the same answer, since the update state compares the remote digest with what each runs.
func questionKey(target *checkmodel.CheckTarget, defaults labels.Defaults) string {
	running := make([]string, 0, len(target.Platforms))
	for _, supplied := range target.Platforms {
		running = append(running, supplied.Platform.String()+"="+supplied.RunningDigest)
	}

	sort.Strings(running)

	return targetKey(target, defaults) + "\x00" + target.RunningDigest + "\x00" +
		strings.Join(running, ",")
}

// policyKey renders the update policy, which is the rest of what decides the answer: two containers
// of one image under different runhold.* labels are two questions, not one.
func policyKey(policy *labels.Policy) string {
	return string(policy.Update) + "\x00" + policy.DeclaredImage
}

func isComposeOneOff(cont *db.Container) bool {
	value := labels.DecodeNullJSONStrict(cont.Labels)[composelabels.OneOff]

	return strings.EqualFold(value, "true")
}

// platformKey renders a target's platform set for deduplication. An empty set is its own key: two
// containers whose platform was never collected ask the same question, and both fall back to the
// default platform.
func platformKey(target *checkmodel.CheckTarget) string {
	parts := make([]string, 0, len(target.Platforms))
	for _, supplied := range target.Platforms {
		parts = append(parts, supplied.Platform.String())
	}

	sort.Strings(parts)

	return strings.Join(parts, ",")
}

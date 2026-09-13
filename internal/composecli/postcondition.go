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

package composecli

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/leinardi/runhold/internal/composelabels"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/image"
)

// PostconditionWait bounds how long the agent watches the node after `up` before deciding it
// cannot say what happened.
//
// Two minutes because that is the quiescence window plus room for instances to come back and a
// healthcheck's first probes to run. It is the second rung of the deadline ladder — see AgentBudget
// for why the order of these numbers is the design rather than a detail.
const PostconditionWait = 2 * time.Minute

// settleInterval is how often the node is re-observed while waiting for the instances to come back.
// Overridable per request, so the poll path itself is reachable in a test.
const settleInterval = 2 * time.Second

// Docker's own healthcheck vocabulary. A container whose healthcheck has not reported yet is
// `starting`, which is neither a pass nor a failure and is the one state worth waiting out.
const (
	healthStarting  = "starting"
	healthHealthy   = "healthy"
	healthUnhealthy = "unhealthy"
)

// Health is what the daemon says about one container's healthcheck.
//
// Configured is separate from Status on purpose: "no healthcheck declared" and "unhealthy" are
// opposite answers, and folding them into one empty-or-value string would fail every image that
// does not ship a healthcheck.
type Health struct {
	Configured bool
	Status     string
	Running    bool
}

// Node is how the postcondition looks at the world.
//
// Two functions rather than a Docker client, because what this needs is small and the package that
// owns the Docker SDK is not this one: Observe answers "what is on this engine now" and Health
// answers the one question a list response cannot ("did this instance actually come back"). Passing
// them in also makes every branch of the outcome matrix reachable in a test without a daemon.
type Node struct {
	// Observe returns the current containers, networks and volumes of this engine.
	Observe func(ctx context.Context) (*Facts, error)
	// Health reports one container's healthcheck state. Only called for containers that are part of
	// the target service.
	Health func(ctx context.Context, containerID string) (Health, error)
}

// ResourceSnapshot is the identity of every network and volume a project owns or declares, taken at
// one instant.
//
// Identities, not names, and the difference is the whole reason this type exists: a volume removed
// and recreated under the same name is a different volume with none of the old one's data, and a
// comparison by name would call that pair equal. Networks are keyed by their Docker ID; volumes,
// which have no ID, by the fields that change when one is replaced.
//
// External resources are included even though `up` never creates or removes one. The project
// declares them, the preflight proved they were there, and if one disappears while a refresh runs
// then something the operation never authorized has happened to a resource it depends on — which is
// exactly what this comparison is for. The cost is that unrelated churn on a shared external
// resource can also trip it; a false "something changed" is the safe direction.
type ResourceSnapshot struct {
	Networks map[string]string
	Volumes  map[string]string
}

// changed names the kind of difference between two snapshots, and whether there is one at all.
func (s ResourceSnapshot) changed(other ResourceSnapshot) (Cause, bool) {
	if !sameIdentities(s.Networks, other.Networks) {
		return CauseNetworkChanged, true
	}

	if !sameIdentities(s.Volumes, other.Volumes) {
		return CauseVolumeChanged, true
	}

	return "", false
}

func sameIdentities(before, after map[string]string) bool {
	if len(before) != len(after) {
		return false
	}

	for key, identity := range before {
		if after[key] != identity {
			return false
		}
	}

	return true
}

// identityFieldSeparator joins the fields of a composite identity. A unit separator rather than a
// dash or a colon: it cannot occur in a driver name, a mount point or a timestamp, so two different
// objects cannot be spelled into the same identity by a value that happens to contain the joiner.
const identityFieldSeparator = "\x1f"

// The two kinds of entry a snapshot holds, kept apart so a Compose-managed object and an external
// one of the same name can never be mistaken for each other.
const (
	keyCompose  = "compose:"
	keyExternal = "external:"
)

// networkIdentity is a network's Docker ID, which is regenerated when one is removed and recreated.
func networkIdentity(net *dockerclient.NetworkInfo) string {
	return net.NetworkID
}

// volumeIdentity is what tells one volume from another wearing its name.
//
// A volume has no ID, so a removed-and-recreated one is identical in name, driver and mount point
// while its contents are gone. The creation time is the only field that moves, which is why a
// volume that reports none has no identity here at all rather than a stable-looking one: a
// third-party driver need not report one, and folding its absence into an identity would make every
// replacement on that driver compare equal — the failure this comparison exists to catch, arriving
// silently. requireProvableIdentity refuses such a project before anything runs.
func volumeIdentity(vol *dockerclient.VolumeInfo) string {
	if strings.TrimSpace(vol.CreatedAt) == "" {
		return ""
	}

	return strings.Join(
		[]string{vol.Driver, vol.Mountpoint, vol.CreatedAt},
		identityFieldSeparator,
	)
}

// identities reduces the objects a declaration check looked at to the snapshot it compares later.
//
// Two kinds of entry, keyed apart so a Compose-managed object and an external one of the same name
// can never be mistaken for each other: everything this project's Compose labels claim, and every
// declared external resource by the name the project names it with.
func identities(
	objects []object,
	project string,
	keys []string,
	external map[string]string,
) map[string]string {
	snapshot := make(map[string]string, len(objects))

	byName := make(map[string]string, len(objects))

	for _, obj := range objects {
		byName[obj.name] = obj.identity

		if obj.labels[composelabels.Project] == project {
			snapshot[keyCompose+obj.name] = obj.identity
		}
	}

	for _, key := range keys {
		realName, isExternal := external[key]
		if !isExternal {
			continue
		}

		identity, present := byName[realName]
		if present {
			snapshot[keyExternal+realName] = identity
		}
	}

	return snapshot
}

// requireProvableIdentity refuses a project whose resources cannot be told apart from replacements.
//
// The snapshot is only as good as its weakest entry: one object with no identity is one the
// comparison afterwards would call unchanged whatever happened to it. Refusing here — before
// anything runs — is strictly better than discovering it after `up`, where the honest answer would
// be an unknown outcome and a quarantine for an operation that may well have gone perfectly.
func requireProvableIdentity(snapshot map[string]string, kind string) error {
	names := make([]string, 0, len(snapshot))
	for key := range snapshot {
		names = append(names, key)
	}

	sort.Strings(names)

	for _, key := range names {
		if snapshot[key] != "" {
			continue
		}

		name := key[strings.Index(key, ":")+1:]

		return refuse(ReasonResourceIdentityUnprovable,
			"%s %q reports nothing that would tell it apart from a replacement under the same "+
				"name, so a refresh could not prove it survived",
			kind, safeName(name))
	}

	return nil
}

// InstanceOutcome is what one instance of the service looks like after `up`.
//
// Refreshed and Settled are separate facts because they fail separately: an instance can come back
// on a new digest and never become healthy, and an instance can be perfectly healthy on the digest
// it already had. Collapsing them would make both look like the same kind of half-success.
type InstanceOutcome struct {
	ContainerID string
	// Number is Compose's own container number, which is what ties an instance to the one it
	// replaced. Container IDs do not survive a recreate; this does.
	Number   int
	ImageRef string
	// Digest is the digest observed *now*, never the one expected. History is written from this.
	Digest string
	// Refreshed is whether this instance's digest moved away from what it was before `up`.
	Refreshed bool
	// Settled is whether it came back: running, and healthy where a healthcheck exists.
	Settled bool
	// Health is Docker's own status, empty when no healthcheck is declared.
	Health string
}

// beforeState is everything about the target that the postcondition compares against: the frozen
// scale, the reference every instance ran, the per-number digests, and the resource identities.
type beforeState struct {
	scale    int
	imageRef string
	// digests is the digest each instance ran before the command, by Compose container number.
	digests   map[int]string
	resources ResourceSnapshot
}

// Postcondition is what the agent observed after `up`, reduced to a determination.
//
// A zero exit is not what settles this and neither is a non-zero one. `--pull always` can land a
// digest newer than the one the controller checked, and `up` can return cleanly having recreated
// nothing at all — so the exit status is an input to the decision, and this is the evidence.
type Postcondition struct {
	Determination Determination
	Cause         Cause
	Instances     []InstanceOutcome
	// Digest is the digest every instance agreed on, when they agreed. Empty otherwise, because a
	// single value would then be a claim about instances that do not share one.
	Digest string
}

// verify observes the node after `up` and names what it sees.
//
// The order of the checks is the order of severity, and it matters: a project resource that was
// created, deleted or replaced is reported as an unauthorized change even if every instance came
// back perfectly, because something happened that this operation never asked for and Runhold cannot
// tell what else did.
func verify(
	ctx context.Context,
	node *Node,
	target Target,
	before *beforeState,
	wait, poll time.Duration,
) *Postcondition {
	facts, instances := waitForInstances(ctx, node, target, before.scale, wait, poll)
	if facts == nil {
		// Nothing could be observed at all — the engine stopped answering, or the caller went away
		// mid-wait. Either way the operation's effect is unknown, which is not a failure verdict.
		return &Postcondition{Determination: DeterminationUnevaluated, Cause: CauseNodeUnobservable}
	}

	after := snapshotFrom(facts, target.Project, before.resources)

	cause, differs := before.resources.changed(after)
	if differs {
		return &Postcondition{Determination: DeterminationUnauthorized, Cause: cause}
	}

	switch {
	case len(instances) > before.scale:
		// More instances than the preflight froze: `up` was asked for exactly the observed count,
		// so a larger one is a scale change nobody authorized.
		return &Postcondition{
			Determination: DeterminationUnauthorized,
			Cause:         CauseInstanceCountChanged,
			Instances:     instances,
		}

	case len(instances) < before.scale:
		// An instance that is not there at the end of the wait cannot be judged: it may be gone, or
		// it may be about to be recreated by work the daemon has not finished.
		return &Postcondition{
			Determination: DeterminationUnevaluated,
			Cause:         CauseInstancesMissing,
			Instances:     instances,
		}
	}

	return classifyInstances(before, instances)
}

// classifyInstances turns the per-instance observations into one determination.
//
// An instance whose digest cannot be read on either side is `unknown` rather than `unchanged`: a
// digest Runhold could not observe is not evidence that nothing happened, and reporting one as the
// other is how an audit log ends up claiming knowledge it does not have.
func classifyInstances(before *beforeState, instances []InstanceOutcome) *Postcondition {
	var refreshed, stale int

	for idx := range instances {
		instance := &instances[idx]

		previous, known := before.digests[instance.Number]
		if !known || previous == "" || instance.Digest == "" {
			return &Postcondition{
				Determination: DeterminationUnevaluated,
				Cause:         CauseDigestUnobservable,
				Instances:     instances,
			}
		}

		if !sameBaseReference(before.imageRef, instance.ImageRef) {
			return &Postcondition{
				Determination: DeterminationUnauthorized,
				Cause:         CauseImageReferenceChanged,
				Instances:     instances,
			}
		}

		instance.Refreshed = instance.Digest != previous

		switch {
		case !instance.Settled:
			// Counted as neither: an instance that did not come back is not proof that it was
			// refreshed, and not proof that nothing happened to it either.
		case instance.Refreshed:
			refreshed++
		default:
			stale++
		}
	}

	total := len(instances)

	result := &Postcondition{Instances: instances, Digest: consensusDigest(instances)}

	switch {
	case refreshed == total:
		result.Determination = DeterminationRefreshed
	case stale == total:
		result.Determination = DeterminationUnchanged
	default:
		result.Determination = DeterminationMixed
		result.Cause = CauseInstancesDiffer
	}

	return result
}

// sameBaseReference reports whether two references name the same repository and tag. The digest is
// deliberately not compared: a moved digest is what the operation is for.
func sameBaseReference(before, after string) bool {
	first, err := image.Parse(before)
	if err != nil {
		return false
	}

	second, err := image.Parse(after)
	if err != nil {
		return false
	}

	return first.Registry == second.Registry &&
		first.Repository == second.Repository &&
		first.Tag == second.Tag
}

// consensusDigest is the digest every instance runs, or empty when they do not all run one.
//
// Empty rather than "the first one": history is written from this value, and a single digest
// standing for a set that does not share one would record something no instance is running.
func consensusDigest(instances []InstanceOutcome) string {
	if len(instances) == 0 {
		return ""
	}

	digest := instances[0].Digest
	for idx := range instances {
		if instances[idx].Digest != digest {
			return ""
		}
	}

	return digest
}

// waitForInstances polls until the service's instances have come back, or the wait runs out.
//
// "Come back" is exactly the frozen count, all running, and none still starting up a healthcheck.
// An *unhealthy* instance ends the wait rather than extending it: unhealthy is an observation, and
// waiting two more minutes for it to change would turn a fact Runhold can report into an unknown it
// cannot.
//
// The returned facts are the last successful observation, nil when there was none.
func waitForInstances(
	ctx context.Context,
	node *Node,
	target Target,
	scale int,
	wait, poll time.Duration,
) (*Facts, []InstanceOutcome) {
	if wait <= 0 {
		wait = PostconditionWait
	}

	if poll <= 0 {
		poll = settleInterval
	}

	deadline := time.Now().Add(wait)

	var (
		lastFacts     *Facts
		lastInstances []InstanceOutcome
	)

	for {
		facts, err := node.Observe(ctx)
		if err == nil {
			instances := observeInstances(ctx, node, facts, target)

			lastFacts = facts
			lastInstances = instances

			if len(instances) == scale && allBack(instances) {
				return facts, instances
			}
		}

		if !time.Now().Before(deadline) {
			return lastFacts, lastInstances
		}

		select {
		case <-ctx.Done():
			return lastFacts, lastInstances
		case <-time.After(poll):
		}
	}
}

// allBack reports whether every instance has reached a state worth judging: running, and past the
// starting phase of its healthcheck if it has one.
func allBack(instances []InstanceOutcome) bool {
	for idx := range instances {
		if instances[idx].Health == healthStarting {
			return false
		}

		if !instances[idx].Settled && instances[idx].Health != healthUnhealthy {
			return false
		}
	}

	return true
}

// observeInstances reduces the containers backing the target service to per-instance observations.
//
// Health is asked of the daemon per container, because list responses do not carry it. A container
// whose health cannot be read is treated as not settled rather than as healthy: the wait exists to
// establish that the instances came back, and an unanswered question is not an affirmative answer.
func observeInstances(
	ctx context.Context,
	node *Node,
	facts *Facts,
	target Target,
) []InstanceOutcome {
	instances := make([]InstanceOutcome, 0, len(facts.Containers))

	for idx := range facts.Containers {
		cont := &facts.Containers[idx]

		if cont.SwarmTaskID != "" || cont.SwarmServiceID != "" {
			continue
		}

		if cont.Labels[composelabels.Project] != target.Project ||
			cont.Labels[composelabels.Service] != target.Service {
			continue
		}

		if strings.EqualFold(cont.Labels[composelabels.OneOff], "true") {
			continue
		}

		instances = append(instances, observeInstance(ctx, node, cont))
	}

	sort.Slice(instances, func(first, second int) bool {
		if instances[first].Number != instances[second].Number {
			return instances[first].Number < instances[second].Number
		}

		return instances[first].ContainerID < instances[second].ContainerID
	})

	return instances
}

func observeInstance(
	ctx context.Context,
	node *Node,
	cont *dockerclient.ContainerInfo,
) InstanceOutcome {
	number, err := strconv.Atoi(strings.TrimSpace(cont.Labels[composelabels.ContainerNumber]))
	if err != nil {
		number = 0
	}

	instance := InstanceOutcome{
		ContainerID: cont.ContainerID,
		Number:      number,
		ImageRef:    cont.ImageRef,
		Digest:      cont.ImageDigest,
	}

	if cont.Status != statusRunning {
		return instance
	}

	health, err := node.Health(ctx, cont.ContainerID)
	if err != nil {
		return instance
	}

	instance.Health = health.Status

	instance.Settled = health.Running &&
		(!health.Configured || health.Status == healthHealthy)

	return instance
}

// snapshotFrom rebuilds the identity snapshot from a later observation, by the same rule the
// before-image was built with.
//
// Rebuilt rather than looked up key by key, and the difference is what makes a *creation* visible:
// a project-labeled network that did not exist before appears here as a key the before-image does
// not have, and the comparison sees it. Restricting the rebuild to the keys already known would
// have made the one mutation this check exists to catch — `up` creating a resource — the one it
// could not see.
//
// External resources are the exception and are still looked up by name: they carry no Compose
// label, so there is nothing to enumerate them by. Only the ones the project declared are watched.
func snapshotFrom(facts *Facts, project string, before ResourceSnapshot) ResourceSnapshot {
	networks := make(map[string]string, len(before.Networks))
	volumes := make(map[string]string, len(before.Volumes))

	for idx := range facts.Networks {
		net := &facts.Networks[idx]

		fill(networks, before.Networks, project, net.Labels, net.Name, networkIdentity(net))
	}

	for idx := range facts.Volumes {
		vol := &facts.Volumes[idx]

		fill(volumes, before.Volumes, project, vol.Labels, vol.VolumeName, volumeIdentity(vol))
	}

	return ResourceSnapshot{Networks: networks, Volumes: volumes}
}

// fill records one object's identity under the keys the snapshot rule gives it: its Compose key
// when this project's labels claim it, and its external key when the project declared it by name.
func fill(
	into, before map[string]string,
	project string,
	labels map[string]string,
	name, identity string,
) {
	if labels[composelabels.Project] == project {
		into[keyCompose+name] = identity
	}

	externalKey := keyExternal + name

	_, declared := before[externalKey]
	if declared {
		into[externalKey] = identity
	}
}

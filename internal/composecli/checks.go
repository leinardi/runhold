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
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/leinardi/runhold/internal/composelabels"
	"github.com/leinardi/runhold/internal/composeprobe"
	"github.com/leinardi/runhold/internal/composescan"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/registry/hostnorm"
)

// observed is what the instances backing one service agree on. Every field here is a single value
// because a group that disagreed about it was refused: a refresh has one target, and a group with
// two answers has none.
type observed struct {
	ids          []string
	imageRef     consensus
	platformOS   consensus
	platformArch consensus
	configHash   consensus
}

// consensus is one fact every instance must report, and report the same.
type consensus struct {
	value string
	set   bool
}

// fold records one instance's answer.
//
// An empty value is a refusal, never "not seen yet". Tracking presence with the value itself would
// let one instance's silence be filled in by the next instance's answer — a group containing a
// container whose platform Docker never reported would then pass the binding comparison, and the
// verdict would depend on which container the daemon listed first.
func (c *consensus) fold(value string, missing, mismatch Reason, what, containerID string) error {
	if value == "" {
		return refuse(missing, "container %s reports no %s", short(containerID), what)
	}

	if !c.set {
		c.value = value
		c.set = true

		return nil
	}

	if c.value != value {
		return refuse(mismatch, "the instances do not agree on a %s", what)
	}

	return nil
}

// collectInstances finds the containers backing one Compose service on this node.
//
// Membership is by label, and by both labels: the project label alone can be set by anything and
// does not mean Compose owns the container. Swarm task containers are excluded outright — those
// belong to a service Docker reconciles, and a Compose refresh has no business touching one.
func collectInstances(
	facts *Facts,
	project, service string,
) ([]*dockerclient.ContainerInfo, error) {
	var instances []*dockerclient.ContainerInfo

	for idx := range facts.Containers {
		cont := &facts.Containers[idx]

		if cont.SwarmTaskID != "" || cont.SwarmServiceID != "" {
			continue
		}

		if cont.Labels[composelabels.Project] != project ||
			cont.Labels[composelabels.Service] != service {
			continue
		}

		instances = append(instances, cont)
	}

	if len(instances) == 0 {
		return nil, refuse(ReasonNoInstances,
			"no container on this node carries the Compose labels for %q/%q",
			safeName(project), safeName(service))
	}

	return instances, nil
}

// checkInstances is checks 5 and 6: the instances are real service instances, they are all running
// and settled, they are distinguishable, and they agree about what they run.
func checkInstances(instances []*dockerclient.ContainerInfo) (*observed, error) {
	result := &observed{ids: make([]string, 0, len(instances))}

	numbers := make(map[int]bool, len(instances))

	for _, cont := range instances {
		err := checkInstance(cont, numbers)
		if err != nil {
			return nil, err
		}

		err = result.fold(cont)
		if err != nil {
			return nil, err
		}

		result.ids = append(result.ids, cont.ContainerID)
	}

	sort.Strings(result.ids)

	return result, nil
}

// checkInstance is the per-instance half: what disqualifies one container on its own.
func checkInstance(cont *dockerclient.ContainerInfo, numbers map[int]bool) error {
	if strings.EqualFold(cont.Labels[composelabels.OneOff], "true") {
		return refuse(ReasonOneOff,
			"container %s is a one-off `compose run` invocation, not a service instance",
			short(cont.ContainerID))
	}

	if cont.Status != statusRunning {
		return refuse(ReasonNotAllRunning,
			"container %s is %q; every instance must be running, and `up` would start a stopped "+
				"one rather than refresh it",
			short(cont.ContainerID), cont.Status)
	}

	// Docker's *health* is deliberately not consulted, and the omission is stated rather than
	// silently absent: ContainerInfo carries no health status — the list response does not report
	// one and no inspect fills it in — so a check on it would be a guarantee this package cannot
	// keep. "Running" is the settled state this can actually establish, and it already excludes
	// every transitional one Docker names: created, restarting, removing, paused.
	//
	// The container number is what tells two instances of one service apart, and `up --scale`
	// reasons in terms of it. An instance without a usable one, or two sharing one, leaves no way
	// to say which containers the operation is about.
	raw := cont.Labels[composelabels.ContainerNumber]

	number, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || number <= 0 {
		return refuse(ReasonAmbiguousInstances,
			"container %s carries no usable Compose container number", short(cont.ContainerID))
	}

	if numbers[number] {
		return refuse(ReasonAmbiguousInstances,
			"two instances share Compose container number %d", number)
	}

	numbers[number] = true

	return nil
}

// fold is the across-instances half: every instance must report each fact, and every instance must
// report the same one. The first silence or disagreement refuses.
func (o *observed) fold(cont *dockerclient.ContainerInfo) error {
	containerID := cont.ContainerID

	err := o.imageRef.fold(cont.ImageRef,
		ReasonImageMismatch, ReasonMixedImages, "image reference", containerID)
	if err != nil {
		return err
	}

	err = o.configHash.fold(cont.Labels[composelabels.ConfigHash],
		ReasonConfigHashDrift, ReasonConfigHashDrift, "Compose config hash", containerID)
	if err != nil {
		return err
	}

	err = o.platformOS.fold(cont.PlatformOS,
		ReasonBindingMismatch, ReasonBindingMismatch, "OS", containerID)
	if err != nil {
		return err
	}

	return o.platformArch.fold(cont.PlatformArch,
		ReasonBindingMismatch, ReasonBindingMismatch, "architecture", containerID)
}

// checkBinding is check 0: the facts the controller decided against are the facts here now.
//
// Three of the binding's four fields are re-verified; AnonymouslyResolved is not, because nothing
// observable establishes it. Comparison is by parsed reference rather than by string: two spellings
// of one image ("nginx:1" and "docker.io/library/nginx:1") are the same image, and refusing on the
// spelling would refuse a correct operation.
func checkBinding(binding Binding, obs *observed) error {
	if binding.ImageRef == "" {
		return refuse(ReasonBindingMismatch, "the dispatch binding names no image")
	}

	bound, err := image.Parse(binding.ImageRef)
	if err != nil {
		return refuse(
			ReasonBindingMismatch,
			"the dispatch binding's image reference is unparseable",
		)
	}

	running, err := image.Parse(obs.imageRef.value)
	if err != nil {
		// Docker reports an image ID here when a container was created from one rather than from a
		// reference, and there is then no repository or tag for a refresh to re-resolve.
		return refuse(ReasonImageMismatch,
			"the running instances name no parseable image reference")
	}

	// Check 5: same repository *and* same tag. A digest difference is the whole point of the
	// operation, so it is deliberately not compared.
	if bound.Registry != running.Registry ||
		bound.Repository != running.Repository ||
		bound.Tag != running.Tag {
		return refuse(ReasonImageMismatch,
			"the instances run %s, not the %s Runhold checked",
			image.BaseRef(running), image.BaseRef(bound))
	}

	err = checkBoundPlatform(binding, obs)
	if err != nil {
		return err
	}

	return checkBoundRegistry(binding, running)
}

// checkBoundPlatform compares the platform the controller checked against the containers' own.
//
// An instance whose platform Docker did not report was already refused when the instances were
// folded together, so by here there is a platform to compare. A node can run containers of another
// platform under emulation, which is why "the daemon did not tell us" can never stand in for "it
// matches": a per-platform image check applied to the wrong platform yields a digest for an image
// these containers would never run.
func checkBoundPlatform(binding Binding, obs *observed) error {
	if binding.PlatformOS == "" || binding.PlatformArch == "" {
		return refuse(ReasonBindingMismatch, "the dispatch binding names no platform")
	}

	if binding.PlatformOS != obs.platformOS.value ||
		binding.PlatformArch != obs.platformArch.value {
		return refuse(ReasonBindingMismatch,
			"the instances run %s/%s, not the %s/%s Runhold checked",
			obs.platformOS.value, obs.platformArch.value, binding.PlatformOS, binding.PlatformArch)
	}

	return nil
}

// checkBoundRegistry compares the registry the credential decision was made against with the one
// the running reference actually names, both in canonical form.
func checkBoundRegistry(binding Binding, running image.Ref) error {
	bound, err := hostnorm.Normalize(binding.RegistryHost)
	if err != nil {
		return refuse(ReasonBindingMismatch, "the dispatch binding names no usable registry host")
	}

	observedHost, err := hostnorm.Normalize(running.Registry)
	if err != nil {
		return refuse(ReasonBindingMismatch,
			"the running image reference names no usable registry host")
	}

	if bound != observedHost {
		return refuse(ReasonBindingMismatch,
			"the instances pull from %s, not the %s the credential decision was made against",
			observedHost, bound)
	}

	return nil
}

// requireCLI is check 1: the pinned plugin is installed and usable, and a credential exists for the
// registry the pull will contact.
//
// The plugin is required at its pinned absolute path rather than resolved through a search: plugin
// resolution consults directories an operator's Docker config can redirect, and a refresh must run
// the binary Runhold shipped.
func requireCLI(ctx context.Context, opts *Options, binding Binding) (string, error) {
	plugin, err := composeprobe.RequirePlugin(opts.PluginPath)
	if err != nil {
		return "", refuse(ReasonCLIUnavailable, "the pinned Compose plugin is not usable")
	}

	_, err = composeprobe.ProbeCLI(ctx, opts.Run, opts.PluginPath)
	if err != nil {
		// Only a refusal is a verdict. composeprobe deliberately returns a caller-context
		// cancellation as something else, and reporting that as "the plugin is unusable" would
		// record an agent shutting down as a permanent fact about the operator's node.
		if !errors.Is(err, composeprobe.ErrRefused) {
			return "", fmt.Errorf("probe the Compose CLI: %w", err)
		}

		return "", refuse(ReasonCLIUnavailable,
			"the Compose plugin did not report a usable version")
	}

	// A nil config is a real state: no DOCKER_CONFIG mounted, or one this agent refused to hand to
	// the CLI. Either way the only image that can still be pulled is one the controller resolved
	// with no credential at all.
	if opts.DockerConfig == nil {
		if binding.AnonymouslyResolved {
			return plugin, nil
		}

		return "", refuse(ReasonNoCredential,
			"no usable Docker config on this node, and %s was not resolved anonymously",
			binding.RegistryHost)
	}

	err = opts.DockerConfig.Permit(binding.RegistryHost, binding.AnonymouslyResolved)
	if err != nil {
		return "", refuse(ReasonNoCredential,
			"no usable credential for %s on this node", binding.RegistryHost)
	}

	return plugin, nil
}

// checkProjectFiles is checks 2, 3 and 6a: the project is a shape this refresh can account for, its
// files are readable, they mean the same file to the daemon, and the target service resolves to
// exactly one image.
//
// The scan is re-run here rather than reused from the capability report on purpose. Capability is
// periodic; this is the moment the operation actually happens, and a file edited in between is
// precisely what the re-check exists to catch.
func checkProjectFiles(
	ctx context.Context,
	opts *Options,
	target Target,
) (*composescan.Result, error) {
	scan, err := scanProject(ctx, opts)
	if err != nil {
		return nil, err
	}

	// The working directory is checked alongside the files, and canonicalized the same way they
	// are. Compose resolves every relative path in the project against it, so a working directory
	// the agent cannot open, or one that resolves through a symlink to somewhere the daemon does
	// not see, breaks the identity of every path beneath it at once.
	workingDir, err := filepath.EvalSymlinks(opts.Project.WorkingDir)
	if err != nil {
		return nil, refuse(ReasonFilesUnreadable,
			"the project's working directory cannot be resolved")
	}

	paths := append([]string{workingDir}, scan.Paths...)

	// Both of these only ever refuse — neither takes a context, so neither has a transient failure
	// to tell apart from a verdict.
	err = composeprobe.ProbeReadable(paths)
	if err != nil {
		return nil, refuse(ReasonFilesUnreadable, "a file this project depends on cannot be read")
	}

	err = composeprobe.ProvePathIdentity(opts.Environment, paths)
	if err != nil {
		return nil, refuse(ReasonPathIdentityUnproven,
			"the agent cannot prove it reads the same project files the daemon reads")
	}

	// 6a. composescan refuses every secondary image source it knows of — an image-backed mount
	// above all — so a service that came through it with an image named is a service with exactly
	// one. A service with none named nothing `--pull always` could act on.
	if scan.Images[target.Service] == "" {
		return nil, refuse(ReasonProjectUnsupported,
			"service %q does not resolve to exactly one image", safeName(target.Service))
	}

	return scan, nil
}

// scanProject reads the project's own files, separating a verdict about them from a failure to
// reach one.
//
// The scan is re-run at every entry point rather than cached from the capability report: capability
// is periodic, and a file edited between then and now is exactly what these checks exist to catch.
func scanProject(ctx context.Context, opts *Options) (*composescan.Result, error) {
	limits := opts.Limits
	if limits == (composescan.Limits{}) {
		limits = composescan.DefaultLimits()
	}

	scan, err := composescan.Scan(ctx, composescan.Project{
		WorkingDir:  opts.Project.WorkingDir,
		ConfigFiles: opts.Project.ConfigFiles,
		EnvFiles:    opts.Project.EnvFiles,
	}, limits)
	if err != nil {
		// composescan documents a refusal as permanent and a canceled caller context as something
		// else entirely. Flattening both into "unsupported project shape" would tell an operator
		// their Compose file is the problem because the agent was shutting down.
		if !errors.Is(err, composescan.ErrRefused) {
			return nil, fmt.Errorf("scan the Compose project: %w", err)
		}

		return nil, refuse(ReasonProjectUnsupported,
			"the project's files are a shape this refresh cannot account for")
	}

	return scan, nil
}

// checkDeclaration is the rest of check 6 and check 7: the project still declares this service, and
// its declaration is the one the running instances were created from.
func checkDeclaration(
	ctx context.Context,
	opts *Options,
	plugin string,
	target Target,
	obs *observed,
) (string, error) {
	services, err := listNames(ctx, opts, plugin, subcommandServices)
	if err != nil {
		return "", err
	}

	// A service the project no longer declares is the orphan case: its containers are still running
	// but nothing declares them, and `up` would not refresh them — it would fail to find them.
	if !slices.Contains(services, target.Service) {
		return "", refuse(ReasonServiceNotDeclared,
			"project %q no longer declares service %q",
			safeName(target.Project), safeName(target.Service))
	}

	hash, err := configHash(ctx, opts, plugin, target.Service)
	if err != nil {
		return "", err
	}

	// Necessary but not sufficient, and the plan says so: Compose's ServiceHash deliberately zeroes
	// Build, PullPolicy, Scale, Deploy.Replicas, DependsOn and Profiles before hashing, so parity
	// here does not prove the file is unchanged in those respects. The argv pins each of them
	// explicitly; this check covers everything else.
	if hash != obs.configHash.value {
		return "", refuse(ReasonConfigHashDrift,
			"the declaration for %q has changed since its instances were created",
			safeName(target.Service))
	}

	return hash, nil
}

// declaredResources is what check 8 proved: the project's declared model keys, each tied to a real
// object, plus the identity snapshot of everything it looked at.
type declaredResources struct {
	networks []string
	volumes  []string
	snapshot ResourceSnapshot
}

// checkDeclaredResources is check 8: every project-level network and volume the project declares
// already exists, and its identity is proven.
//
// It exists because `up <service>` creates missing project resources — `--no-deps` bounds dependent
// *services* and says nothing about them — so an absent one turns a digest refresh into a
// resource-creating operation, which is a runtime mutation outside this operation's remit.
//
// Identity is proven through Compose's own labels, never by name. `config --networks` and
// `--volumes` return logical model keys, which Compose maps to real names by prefixing the project
// — except for a `name:` or `external:` resource, where it does not. A key whose real object cannot
// be proven refuses: an unrelated object that merely matches a guessed name would satisfy a gate
// that is supposed to prove the project's own resource is already there.
func checkDeclaredResources(
	ctx context.Context,
	opts *Options,
	plugin string,
	target Target,
	facts *Facts,
	scan *composescan.Result,
) (*declaredResources, error) {
	networkKeys, err := listNames(ctx, opts, plugin, subcommandNetworks)
	if err != nil {
		return nil, err
	}

	volumeKeys, err := listNames(ctx, opts, plugin, subcommandVolumes)
	if err != nil {
		return nil, err
	}

	networks := make([]object, 0, len(facts.Networks))
	for idx := range facts.Networks {
		networks = append(networks, object{
			name:     facts.Networks[idx].Name,
			labels:   facts.Networks[idx].Labels,
			identity: networkIdentity(&facts.Networks[idx]),
		})
	}

	volumes := make([]object, 0, len(facts.Volumes))
	for idx := range facts.Volumes {
		volumes = append(volumes, object{
			name:     facts.Volumes[idx].VolumeName,
			labels:   facts.Volumes[idx].Labels,
			identity: volumeIdentity(&facts.Volumes[idx]),
		})
	}

	err = requirePresent(networks, target.Project, composelabels.Network,
		networkKeys, scan.ExternalNetworks, "network")
	if err != nil {
		return nil, err
	}

	err = requirePresent(volumes, target.Project, composelabels.Volume,
		volumeKeys, scan.ExternalVolumes, "volume")
	if err != nil {
		return nil, err
	}

	snapshot := ResourceSnapshot{
		Networks: identities(networks, target.Project, networkKeys, scan.ExternalNetworks),
		Volumes:  identities(volumes, target.Project, volumeKeys, scan.ExternalVolumes),
	}

	// The snapshot has to be usable as a before-image, not merely present: an object it cannot tell
	// from a replacement is one the comparison after `up` would call unchanged whatever happened.
	err = requireProvableIdentity(snapshot.Networks, "network")
	if err != nil {
		return nil, err
	}

	err = requireProvableIdentity(snapshot.Volumes, "volume")
	if err != nil {
		return nil, err
	}

	return &declaredResources{
		networks: networkKeys,
		volumes:  volumeKeys,
		snapshot: snapshot,
	}, nil
}

// object is one real Docker network or volume, reduced to what proving a declaration needs.
type object struct {
	name     string
	labels   map[string]string
	identity string
}

// requirePresent refuses unless every declared key names something that is already there.
//
// Two kinds of declaration, proven two ways, because Compose itself treats them differently:
//
//   - A Compose-managed resource is one Compose creates and stamps its own labels on. It is proven
//     through those labels, never by name: `config --networks` returns logical model keys, which
//     Compose maps to real names by prefixing the project — except where a `name:` override says
//     otherwise — so a guessed name would attribute an unrelated object and satisfy a gate that
//     exists to prove *this project's* resource is there.
//   - An `external: true` resource is one Compose never creates and never labels, so no label proof
//     is possible. Its name *is* its identity, which is exactly what Compose matches on, and the
//     risk this gate exists for does not apply: `up` does not create an external resource, it fails
//     when one is missing. Demanding a Compose label here would permanently refuse every project
//     that shares an external network — a very common shape — with a reason that is untrue.
func requirePresent(
	objects []object,
	project, keyLabel string,
	keys []string,
	external map[string]string,
	kind string,
) error {
	labeled := make(map[string]bool, len(objects))
	named := make(map[string]bool, len(objects))

	for _, obj := range objects {
		named[obj.name] = true

		if obj.labels[composelabels.Project] != project {
			continue
		}

		key := obj.labels[keyLabel]
		if key != "" {
			labeled[key] = true
		}
	}

	for _, key := range keys {
		realName, isExternal := external[key]
		if isExternal {
			if !named[realName] {
				return refuse(ReasonDeclaredResourceMissing,
					"project %q declares external %s %q, which names no %s on this node",
					project, kind, safeName(realName), kind)
			}

			continue
		}

		if !labeled[key] {
			return refuse(ReasonDeclaredResourceMissing,
				"project %q declares %s %q, and no %s on this node carries this project's Compose "+
					"labels for it; a refresh would create it",
				project, kind, safeName(key), kind)
		}
	}

	return nil
}

// safeName bounds and strips a name before it reaches a refusal detail.
//
// These come from CLI stdout and from the project's own files, which are operator-controlled text:
// a control character, or a great deal of one, in a reason that reaches logs and the API is a small
// problem, but it is one this package promises not to have.
func safeName(name string) string {
	const maxDetailName = 64

	var builder strings.Builder

	for _, char := range name {
		if builder.Len() >= maxDetailName {
			builder.WriteString("…")

			break
		}

		if unicode.IsPrint(char) {
			builder.WriteRune(char)

			continue
		}

		builder.WriteRune('?')
	}

	return builder.String()
}

// short trims a container ID to the 12 characters Docker itself displays. Full IDs are not secret,
// but a refusal an operator reads should match what `docker ps` shows them.
func short(containerID string) string {
	const displayed = 12

	if len(containerID) <= displayed {
		return containerID
	}

	return containerID[:displayed]
}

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

// Package composeplan is what a Compose digest refresh is about, decided from the controller's own
// state: which containers back a workload, what the dispatch is authorized against, and the exact
// command the node would run.
//
// It exists because two callers ask the same questions and must get the same answers. An operator
// pressing refresh and the scheduler firing on a timer dispatch the same operation against the same
// target, and a second implementation of "which containers count" or "which image check decided
// this" would eventually offer through one path what the other refuses — or worse, pin `--scale` to
// a different number than the confirmation dialog showed.
//
// Nothing here is a gate the agent trusts. Every fact is established again on the node, against
// what is actually there, immediately before the command runs; this is what lets the controller
// answer fast and refuse early.
package composeplan

import (
	"encoding/json"
	"log/slog"
	"strings"

	"github.com/leinardi/runhold/internal/composecap"
	"github.com/leinardi/runhold/internal/composecli"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/registry/hostnorm"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// statusRunning is the only container state an instance may be in.
//
// A stopped instance is not one `up` would refresh — it is one `up` would *start*, which is a
// deployment rather than a digest refresh. Counting it would also pin `--scale` to a number that is
// not what is deployed.
const statusRunning = "running"

// Instances are the containers backing one Compose service on one node, right now.
//
// Scoped to a node because a Compose workload is: two nodes each running a project called "media"
// are running two unrelated projects. One-off `compose run` containers carry the project's labels
// without being instances of it, and a Swarm task container belongs to a service Docker
// reconciles — both are excluded, exactly as the workload projection excludes them.
func Instances(containers []db.Container, agentID, project, service string) []*db.Container {
	var instances []*db.Container

	for idx := range containers {
		cont := &containers[idx]

		if !cont.AgentID.Valid || cont.AgentID.String != agentID ||
			cont.ComposeProject.String != project ||
			cont.ComposeService.String != service {
			continue
		}

		if !IsInstance(cont) {
			continue
		}

		instances = append(instances, cont)
	}

	return instances
}

// Facts are the registry facts a refresh is authorized against.
type Facts struct {
	// RegistryHost is the normalized registry the pull will contact, which is what decides the
	// credential the operation needs.
	RegistryHost string
	// AnonymouslyResolved records that the check that last resolved this image matched no
	// credential. Evidence, not an observation: nothing about a running container reveals it.
	AnonymouslyResolved bool
}

// RegistryFacts reads which registry a workload pulls from and whether the check that last resolved
// its image needed a credential.
//
// The host comes from the *running* reference, not from the checked one. A declared-image override
// can point the check at another registry entirely — that is what it is for — but `up --pull always`
// contacts the registry the container's own image names, and the agent re-derives that host and
// refuses a binding that disagrees with it. The credential decision has to be about the registry the
// pull will reach.
//
// The anonymity fact comes from the checks the caller looked up for the resolved reference, narrowed
// to this platform and to a check that actually succeeded: the flag says nothing after a failed one,
// and a row from another platform answers a different question than the one being asked.
func RegistryFacts(checks []db.ImageCheck, runningRef, platform string) (Facts, bool) {
	ref, err := image.Parse(runningRef)
	if err != nil {
		return Facts{}, false
	}

	host, err := hostnorm.Normalize(ref.Registry)
	if err != nil {
		return Facts{}, false
	}

	facts := Facts{RegistryHost: host}

	if platform == "" {
		return facts, true
	}

	for idx := range checks {
		if checks[idx].Platform == platform && checks[idx].LastSuccessAt.Valid {
			facts.AnonymouslyResolved = checks[idx].Anonymous

			break
		}
	}

	return facts, true
}

// Binding is the set of facts the agent re-verifies before it runs anything.
//
// Built from one instance because the instances have already been shown to agree: a group that did
// not is reported as mixed and never reaches here. What travels is what the controller decided
// against, and the agent refuses on any mismatch.
func Binding(instance *db.Container, facts Facts) wire.ComposeRefreshBinding {
	return wire.ComposeRefreshBinding{
		ImageRef:            instance.ImageRef,
		PlatformOS:          instance.PlatformOS.String,
		PlatformArch:        instance.PlatformArch.String,
		RegistryHost:        facts.RegistryHost,
		AnonymouslyResolved: facts.AnonymouslyResolved,
	}
}

// Command is the exact command a refresh would run on the node.
//
// Rendered from the invocation that node reported, through composecli's own argv builder — the same
// code the child process is started with. A controller-side approximation would eventually describe
// a command other than the one that runs, which is the one thing a dangerous-action preflight must
// not do.
func Command(
	invocation *composecap.Invocation,
	project, service string,
	scale int,
) []string {
	if invocation == nil || scale < 1 {
		return nil
	}

	args, err := composecli.RefreshArgs(&config.ComposeProjectConfig{
		ProjectName: project,
		WorkingDir:  invocation.WorkingDir,
		ConfigFiles: invocation.ConfigFiles,
		EnvFiles:    invocation.EnvFiles,
		Profiles:    invocation.Profiles,
	}, service, scale)
	if err != nil {
		return nil
	}

	return append([]string{invocation.Plugin}, args...)
}

// ProjectInvocation is the reported invocation for one project on one agent, nil when the node has
// not said what it would run.
func ProjectInvocation(
	capability *composecap.Capability,
	project string,
) *composecap.Invocation {
	if capability == nil {
		return nil
	}

	for idx := range capability.Projects {
		if capability.Projects[idx].ProjectName == project {
			return capability.Projects[idx].Invocation
		}
	}

	return nil
}

// Capabilities reads each agent's stored capability report.
//
// A row with no report is absent here rather than false: "this agent has not told us yet" and "this
// agent says no" are different answers, and only the second names a problem an operator can act on.
func Capabilities(agents []db.Agent) map[string]*composecap.Capability {
	result := make(map[string]*composecap.Capability, len(agents))

	for idx := range agents {
		agent := &agents[idx]

		if !agent.ComposeCapability.Valid || agent.ComposeCapability.String == "" {
			continue
		}

		var report composecap.Capability

		err := json.Unmarshal([]byte(agent.ComposeCapability.String), &report)
		if err != nil {
			// A report the controller wrote and cannot read back is a bug, not an answer about the
			// agent; treated as not reported rather than as a refusal.
			logger.L().Warn("decode stored compose capability",
				slog.String("agent_id", agent.AgentID))

			continue
		}

		result[agent.AgentID] = &report
	}

	return result
}

// IsInstance reports whether a container is one of a Compose service's running instances.
//
// Running, because a stopped one is not what `up` would refresh — it is what `up` would *start*,
// which is a deployment rather than a digest refresh, and counting it would pin `--scale` to a
// number that is not what is deployed.
func IsInstance(cont *db.Container) bool {
	return cont.Status == statusRunning && IsBacking(cont)
}

// IsBacking reports whether a container is part of its Compose service at all, running or not.
//
// A one-off `compose run` container carries the project's labels without being part of it, and a
// Swarm task container belongs to a service Docker reconciles. Everything else counts: this is the
// set "does the service agree with itself about what it runs" is answered over, and a stopped
// container on another image is exactly that disagreement.
func IsBacking(cont *db.Container) bool {
	return cont.SwarmServiceID.String == "" && cont.SwarmTaskID.String == "" && !IsOneOff(cont)
}

// composeOneOffLabel is what Compose stamps on a `compose run` container.
const composeOneOffLabel = "com.docker.compose.oneoff"

// IsOneOff reports whether a container is a one-off rather than a service instance.
//
// Docker writes "True", capitalised; the comparison is case-insensitive because this is a label
// Runhold reads rather than writes, and misreading it would count a one-shot command as an instance
// of the workload it borrowed its labels from.
func IsOneOff(cont *db.Container) bool {
	if !cont.Labels.Valid || cont.Labels.String == "" {
		return false
	}

	var lbls map[string]string

	err := json.Unmarshal([]byte(cont.Labels.String), &lbls)
	if err != nil {
		return false
	}

	return strings.EqualFold(lbls[composeOneOffLabel], "true")
}

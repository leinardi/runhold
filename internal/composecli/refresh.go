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
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/leinardi/runhold/internal/composelabels"
)

// AgentBudget is the outermost deadline the agent itself enforces on one refresh.
//
// **The order of the deadlines is the architecture, not a detail.** The controller's dispatcher
// sends no cancellation and simply stops waiting, so a controller deadline that fired first would
// record a timeout while `compose up` was still pulling and recreating — the worst available
// outcome, since the operator would see a failure over a mutation still in flight. The ladder is:
//
//	preflight + CLI budget + postcondition wait  <  agent budget  <  dispatcher  <  intent expiry
//	   30 s        10 min           2 min                13 min          14 min         15 min
//
// The agent owns the inner deadline, so the agent — which can look at the node afterwards and say
// what happened — decides the operation is over, not the controller, which cannot. A slow but
// successful refresh is therefore reported as a success rather than as a timeout.
//
// dispatcher.ComposeRefreshTimeout and dispatcher.IntentExpiry are the two rungs above this one.
const AgentBudget = 13 * time.Minute

// PreflightBudget bounds everything that happens before the command: the preflight's CLI probes and
// the declared-resource re-check's.
//
// It exists because those probes have no deadline of their own, so without it the ladder's slack
// would be spent by whichever phase happened to be slow — and the phase that pays is the last one,
// the postcondition wait, which is where the difference between a reported success and a quarantine
// lives. Thirty seconds is generous for six local `config` invocations, and running out of it is an
// ordinary error rather than a verdict: nothing has been mutated at that point.
const PreflightBudget = 30 * time.Second

// The ladder's inner rungs are asserted at compile time rather than documented and hoped for: a
// conversion of a negative constant to an unsigned type does not compile, so an edit that pushed
// the CLI budget, the kill escalation and the postcondition wait past the agent's own budget fails
// the build instead of silently inverting the order.
const _ = uint64(AgentBudget -
	(PreflightBudget + CLIBudget + TerminateGrace + ReapWait + PostconditionWait))

// Request is one Compose digest refresh, from the dispatched action to a terminal outcome.
type Request struct {
	// Options is the preflight's view of this node: the configured project, the pinned plugin, the
	// runner, the Docker config, the scan limits.
	Options *Options
	// Target and Binding are what the controller dispatched — see Bind.
	Target  Target
	Binding Binding
	// Node is how the operation observes the world before and after the command.
	Node *Node
	// Gate refuses a second refresh of the same target rather than queueing it.
	Gate *Gate
	// DockerHost is the endpoint the agent's own SDK resolved, which the child is pinned to.
	DockerHost string
	// Quiescence bounds how long the agent watches a force-killed operation before giving up. It
	// never establishes an outcome — see Execution.Indeterminate.
	Quiescence Quiescence
	// Budget, Grace, Reap, Wait, Poll and PreflightBudget override the constants. Zero means the
	// constant, which is what production uses; they exist so a test can reach a forced kill, an
	// expired postcondition wait or a second poll without a ten-minute wall clock.
	Budget          time.Duration
	Grace           time.Duration
	Reap            time.Duration
	Wait            time.Duration
	Poll            time.Duration
	PreflightBudget time.Duration
}

// Refresh runs one Compose digest refresh and reports what happened.
//
// The shape of the operation:
//
//  1. Claim the target, or refuse a duplicate outright rather than letting it queue behind the
//     first and start immediately after that one was killed.
//  2. Preflight against what the node looks like now.
//  3. Observe the node again and re-run the declared-resource gate *immediately* before the
//     command: it is the check whose subject can change without anything about the project
//     changing, and a project network removed in that gap turns a digest refresh into a
//     resource-creating operation.
//  4. Run the one allowlisted command, under a bounded budget and its own process group.
//  5. Look at the node afterwards, and name the outcome from what is there — not from the exit
//     status.
//
// Two kinds of return. An *Outcome is always a terminal state, including a refusal: the operation
// has an answer and the rest of Runhold records it. An error means the operation could not be
// carried out at all — the agent is shutting down, the engine stopped answering before anything
// ran — and says nothing about the project.
func Refresh(ctx context.Context, req *Request) (*Outcome, error) {
	if req.Gate == nil {
		// An error rather than a nil dereference: the gate is what makes a duplicate refresh
		// impossible, and a caller that forgot to build one must not silently get an operation with
		// no duplicate protection either.
		return nil, errNoGate
	}

	release, err := req.Gate.Acquire(req.Target)
	if err != nil {
		return refusalOutcome(err)
	}

	defer release()

	// The agent's own deadline, applied here rather than trusted to the caller, so the ladder holds
	// whatever context the executor happens to pass in.
	ctx, cancel := context.WithTimeout(ctx, AgentBudget)
	defer cancel()

	result, before, err := admit(ctx, req)
	if err != nil {
		return refusalOutcome(err)
	}

	execution, err := Execute(ctx, &Invocation{
		Plugin:          result.Plugin,
		Project:         req.Options.Project,
		Service:         req.Target.Service,
		Scale:           result.Scale,
		DockerHost:      req.DockerHost,
		DockerConfigDir: dockerConfigDir(req.Options),
		Budget:          req.Budget,
		Grace:           req.Grace,
		Reap:            req.Reap,
	})
	if err != nil {
		return refusalOutcome(err)
	}

	if execution.Indeterminate() {
		// Watching bounds how long the agent waits before reporting; it cannot upgrade a forced
		// kill to a known outcome, because work already handed to the daemon carries on regardless
		// of what happened to the client that asked for it.
		req.Quiescence.Wait(ctx, func(sampleCtx context.Context) (string, error) {
			return fingerprint(sampleCtx, req)
		})

		return Decide(execution, nil), nil
	}

	return Decide(execution, verify(ctx, req.Node, req.Target, before, req.Wait, req.Poll)), nil
}

// errNoGate is a programming error rather than a fact about the project, so it carries no Reason.
var errNoGate = errors.New("a Compose refresh needs a Gate; without one a duplicate would queue")

// admit runs everything that happens before the command, under its own deadline.
//
// The deadline is the point. The preflight and the freeze re-check spend real time in child
// processes — a CLI probe, four `config` invocations, then a rescan and two more — and none of them
// carries a deadline of its own. Left inside the agent budget alone, a slow preflight would come out
// of the postcondition wait at the far end, turning a refresh that completed into one Runhold could
// not finish watching: an unknown outcome and a quarantine, for an operation that went fine.
func admit(ctx context.Context, req *Request) (*Result, *beforeState, error) {
	budget := req.PreflightBudget
	if budget <= 0 {
		budget = PreflightBudget
	}

	admitCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()

	facts, err := req.Node.Observe(admitCtx)
	if err != nil {
		return nil, nil, fmt.Errorf("observe the node before the preflight: %w", err)
	}

	result, err := Preflight(admitCtx, req.Options, req.Target, req.Binding, facts)
	if err != nil {
		return nil, nil, err
	}

	before, err := freeze(admitCtx, req, result)
	if err != nil {
		return nil, nil, err
	}

	return result, before, nil
}

// freeze takes the before-image the postcondition is judged against, and runs the declared-resource
// gate one last time in the same breath.
//
// The node is observed again rather than reusing the preflight's facts: the CLI probes in between
// take real time, and every value here is one whose change between admission and execution would
// make the comparison afterwards meaningless.
func freeze(ctx context.Context, req *Request, result *Result) (*beforeState, error) {
	facts, err := req.Node.Observe(ctx)
	if err != nil {
		return nil, fmt.Errorf("observe the node before the command: %w", err)
	}

	snapshot, err := CheckDeclaredResources(ctx, req.Options, req.Target, facts)
	if err != nil {
		return nil, err
	}

	instances, err := collectInstances(facts, req.Options.Project.ProjectName, req.Target.Service)
	if err != nil {
		return nil, err
	}

	observed, err := checkInstances(instances)
	if err != nil {
		return nil, err
	}

	// The instances the preflight froze must still be the instances that are there. Anything else —
	// a container recreated, one added, one removed — means the operation would run against a set
	// nobody checked, and `--scale` would be pinned to a count that is no longer what is deployed.
	if !sameIDs(observed.ids, result.ContainerIDs) {
		return nil, refuse(ReasonInstancesChanged,
			"the instances backing %q/%q changed between the preflight and the command",
			safeName(req.Target.Project), safeName(req.Target.Service))
	}

	digests := make(map[int]string, len(instances))

	for _, cont := range instances {
		number, convErr := strconv.Atoi(
			strings.TrimSpace(cont.Labels[composelabels.ContainerNumber]),
		)
		if convErr != nil {
			// checkInstances already refuses an unusable container number, so this is unreachable;
			// skipping rather than defaulting keeps it that way, because number 0 for two instances
			// would silently compare each against the other's digest.
			continue
		}

		// A digest that cannot be read now is one the comparison afterwards would have no answer
		// for, and finding that out after `up` would mean an unknown outcome and a quarantine for a
		// refresh that may have gone perfectly. ContainerInfo.ImageDigest is legitimately empty
		// when the per-image inspect failed or the image carries no repo digest, so this is a real
		// state rather than a defensive branch.
		if cont.ImageDigest == "" {
			return nil, refuse(ReasonDigestUnreadable,
				"container %s reports no image digest, so a refresh could not tell whether its "+
					"digest moved",
				short(cont.ContainerID))
		}

		digests[number] = cont.ImageDigest
	}

	return &beforeState{
		scale:     result.Scale,
		imageRef:  observed.imageRef.value,
		digests:   digests,
		resources: snapshot,
	}, nil
}

// sameIDs compares two frozen instance sets. Both sides are already sorted — checkInstances sorts
// what it returns, and Result.ContainerIDs is what it returned — so this is an element comparison
// rather than a set operation.
func sameIDs(first, second []string) bool {
	if len(first) != len(second) {
		return false
	}

	for idx := range first {
		if first[idx] != second[idx] {
			return false
		}
	}

	return true
}

// dockerConfigDir is the operator's credential directory, or empty when this agent has none — in
// which case only an anonymously-resolved image got this far.
func dockerConfigDir(opts *Options) string {
	if opts.DockerConfig == nil {
		return ""
	}

	return opts.DockerConfig.Dir
}

// fingerprint is one sample of the target's containers, reduced to a string.
//
// It is a shape, not a fact about the operation: a fingerprint that stops changing means only that
// nothing has changed *yet*, which is why quiescence bounds waiting and never names an outcome.
func fingerprint(ctx context.Context, req *Request) (string, error) {
	facts, err := req.Node.Observe(ctx)
	if err != nil {
		return "", fmt.Errorf("sample the node: %w", err)
	}

	var seen []string

	for idx := range facts.Containers {
		cont := &facts.Containers[idx]

		if cont.Labels[composelabels.Project] != req.Target.Project ||
			cont.Labels[composelabels.Service] != req.Target.Service {
			continue
		}

		seen = append(seen, cont.ContainerID+identityFieldSeparator+cont.Status)
	}

	sort.Strings(seen)

	return strings.Join(seen, "\n"), nil
}

// refusalOutcome turns a refusal into a terminal outcome, and leaves anything else an error.
//
// The split is the one the whole package rests on: a Reason is a verdict about the project that the
// rest of Runhold records and shows, while an agent shutting down or an engine that stopped
// answering says nothing about the project and must not be recorded as if it did.
func refusalOutcome(err error) (*Outcome, error) {
	var refusal *RefusalError
	if !errors.As(err, &refusal) {
		return nil, err
	}

	return Refused(refusal.Reason, refusal.Detail), nil
}

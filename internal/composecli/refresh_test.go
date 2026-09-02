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

package composecli_test

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/composecli"
	"github.com/leinardi/runhold/internal/dockerclient"
)

// The digests the instances run before and after the command. A digest that moved is the whole
// point of the operation; one that did not is what "already current" looks like.
const (
	digestOld = "nginx@sha256:1111111111111111111111111111111111111111111111111111111111111111"
	digestNew = "nginx@sha256:2222222222222222222222222222222222222222222222222222222222222222"
)

// TestRefreshArgvIsTheOneCommand pins the command that actually runs.
//
// Every flag is load-bearing and none of it is caller-supplied: `--pull always` is the operation,
// `--no-deps` and `--no-build` keep it to this service, `--scale` pins the count the preflight
// froze — Compose's own ServiceHash excludes scale, so an unpinned `up` would quietly create a
// second container — and the configured profiles must reach the argv, because omitting them changes
// which services Compose considers part of the project and a profile-gated one could be reconciled
// away.
func TestRefreshArgvIsTheOneCommand(t *testing.T) {
	t.Parallel()

	world := newWorld(t)
	world.opts.Project.Profiles = []string{"gpu"}
	world.opts.Project.EnvFiles = []string{".env"}
	world.writeFile(".env", "TAG=1\n")

	node := newNode(t, world)

	outcome, err := composecli.Refresh(t.Context(), node.request())
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}

	if outcome.Determination != composecli.DeterminationUnchanged {
		t.Fatalf("determination = %q (%q), want unchanged for an unmoved digest",
			outcome.Determination, outcome.Cause)
	}

	argv := node.argv()

	for _, expected := range []string{
		"--project-name media",
		"--project-directory " + world.dir,
		"--file " + filepath.Join(world.dir, "compose.yaml"),
		"--env-file " + filepath.Join(world.dir, ".env"),
		"--profile gpu",
		"up --detach --pull always --no-deps --no-build --scale web=1 web",
	} {
		if !strings.Contains(argv, expected) {
			t.Errorf("argv %q does not contain %q", argv, expected)
		}
	}

	// The service is the last bare positional, and nothing else may follow it: a trailing flag
	// would be a different operation than the one the preflight authorized.
	if !strings.HasSuffix(strings.TrimSpace(argv), " web") {
		t.Errorf("argv %q does not end at the target service", argv)
	}
}

// TestQuiescenceFitsInsideTheAgentBudget covers the rung the compile-time assertion cannot: the
// quiescence window is watched *instead of* the postcondition wait, on the force-killed path, and
// the agent's budget has to cover that path too — the kill escalation plus the watching.
func TestQuiescenceFitsInsideTheAgentBudget(t *testing.T) {
	t.Parallel()

	quiescence := composecli.DefaultQuiescence()

	killPath := composecli.CLIBudget + composecli.TerminateGrace +
		composecli.ReapWait + quiescence.Window

	if killPath >= composecli.AgentBudget {
		t.Errorf(
			"a force-killed refresh takes up to %s, which does not fit in the agent's %s budget",
			killPath,
			composecli.AgentBudget,
		)
	}
}

// TestRefreshPostcondition walks the observations the outcome is named from.
//
// Each case changes only what the node looks like after the command, because that is the claim
// under test: a zero exit is not success and a non-zero one is not failure — what is there
// afterwards is.
func TestRefreshPostcondition(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		exitCode   int
		arrange    func(node *node)
		determined composecli.Determination
		cause      composecli.Cause
		history    composecli.HistoryOutcome
		digest     string
		quarantine bool
	}{
		{
			name:       "every instance came back on a new digest",
			arrange:    func(node *node) { node.replaceInstance("container-2", digestNew) },
			determined: composecli.DeterminationRefreshed,
			history:    composecli.HistoryApplied,
			digest:     digestNew,
		},
		{
			name:       "nothing changed, because the tag still resolves to what is deployed",
			arrange:    func(*node) {},
			determined: composecli.DeterminationUnchanged,
			history:    composecli.HistorySkipped,
			digest:     digestOld,
		},
		{
			name:       "the command failed and the postcondition proves it changed nothing",
			exitCode:   1,
			arrange:    func(*node) {},
			determined: composecli.DeterminationUnchanged,
			history:    composecli.HistoryFailed,
			digest:     digestOld,
		},
		{
			name:       "the command failed but the refresh landed anyway",
			exitCode:   1,
			arrange:    func(node *node) { node.replaceInstance("container-2", digestNew) },
			determined: composecli.DeterminationRefreshed,
			history:    composecli.HistoryApplied,
			digest:     digestNew,
		},
		{
			name: "an instance came back unhealthy",
			arrange: func(node *node) {
				node.replaceInstance("container-2", digestNew)
				node.health["container-2"] = composecli.Health{
					Running: true, Configured: true, Status: "unhealthy",
				}
			},
			determined: composecli.DeterminationMixed,
			cause:      composecli.CauseInstancesDiffer,
			history:    composecli.HistoryPartial,
			digest:     digestNew,
		},
		{
			// `--scale` was pinned to the frozen count, so a larger one is a scale change nobody
			// asked for — and Runhold cannot tell what else came with it.
			name: "more instances than the preflight froze",
			arrange: func(node *node) {
				node.replaceInstance("container-2", digestNew)
				node.addAfterInstance("container-3", digestNew, "2")
			},
			determined: composecli.DeterminationUnauthorized,
			cause:      composecli.CauseInstanceCountChanged,
			history:    composecli.HistoryTimeout,
			quarantine: true,
		},
		{
			name:       "an instance never came back",
			arrange:    func(node *node) { node.after.Containers = nil },
			determined: composecli.DeterminationUnevaluated,
			cause:      composecli.CauseInstancesMissing,
			history:    composecli.HistoryTimeout,
			quarantine: true,
		},
		{
			// A digest Runhold could not read is not evidence that nothing happened.
			name:       "the digest cannot be read afterwards",
			arrange:    func(node *node) { node.replaceInstance("container-2", "") },
			determined: composecli.DeterminationUnevaluated,
			cause:      composecli.CauseDigestUnobservable,
			history:    composecli.HistoryTimeout,
			quarantine: true,
		},
		{
			name: "the instance is running a different reference than the one authorized",
			arrange: func(node *node) {
				node.replaceInstance("container-2", digestNew)
				node.after.Containers[0].ImageRef = "nginx:2"
			},
			determined: composecli.DeterminationUnauthorized,
			cause:      composecli.CauseImageReferenceChanged,
			history:    composecli.HistoryTimeout,
			quarantine: true,
		},
		{
			// Container inspection cannot see this at all, which is why the identities are
			// snapshotted: a network removed and recreated shares its name and nothing else.
			name: "the project network was replaced",
			arrange: func(node *node) {
				node.replaceInstance("container-2", digestNew)
				node.after.Networks[0].NetworkID = "net-2"
			},
			determined: composecli.DeterminationUnauthorized,
			cause:      composecli.CauseNetworkChanged,
			history:    composecli.HistoryTimeout,
			quarantine: true,
		},
		{
			name: "a project network was created",
			arrange: func(node *node) {
				node.replaceInstance("container-2", digestNew)
				node.after.Networks = append(node.after.Networks, dockerclient.NetworkInfo{
					NetworkID: "net-9",
					Name:      "media_extra",
					Labels: map[string]string{
						"com.docker.compose.project": "media",
						"com.docker.compose.network": "extra",
					},
				})
			},
			determined: composecli.DeterminationUnauthorized,
			cause:      composecli.CauseNetworkChanged,
			history:    composecli.HistoryTimeout,
			quarantine: true,
		},
		{
			// A volume has no ID: same name, same driver, same mount point, and every byte that was
			// in it gone. The creation time is the only thing that moves.
			name: "the project volume was replaced under the same name",
			arrange: func(node *node) {
				node.replaceInstance("container-2", digestNew)
				node.after.Volumes[0].CreatedAt = "2026-09-02T10:00:00Z"
			},
			determined: composecli.DeterminationUnauthorized,
			cause:      composecli.CauseVolumeChanged,
			history:    composecli.HistoryTimeout,
			quarantine: true,
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			world := newWorld(t)
			node := newNode(t, world)
			node.exitCode = testCase.exitCode

			testCase.arrange(node)

			outcome, err := composecli.Refresh(t.Context(), node.request())
			if err != nil {
				t.Fatalf("refresh: %v", err)
			}

			if outcome.Determination != testCase.determined {
				t.Fatalf("determination = %q (cause %q), want %q",
					outcome.Determination, outcome.Cause, testCase.determined)
			}

			if testCase.cause != "" && outcome.Cause != testCase.cause {
				t.Errorf("cause = %q, want %q", outcome.Cause, testCase.cause)
			}

			if outcome.History != testCase.history {
				t.Errorf("history = %q, want %q", outcome.History, testCase.history)
			}

			if outcome.Quarantine != testCase.quarantine {
				t.Errorf("quarantine = %v, want %v", outcome.Quarantine, testCase.quarantine)
			}

			// History is written from what was observed, never from what was expected.
			if testCase.digest != "" && outcome.Digest != testCase.digest {
				t.Errorf("digest = %q, want the observed %q", outcome.Digest, testCase.digest)
			}
		})
	}
}

// TestRefreshMixedInstances is the one row the per-instance table exists for: Runhold looked and
// saw some instances refreshed and some not. It is `partial`, not `indeterminate` — the audit
// vocabulary keeps "we saw a mixed result" and "we could not see" apart on purpose.
func TestRefreshMixedInstances(t *testing.T) {
	t.Parallel()

	world := newWorld(t)
	world.addInstance("container-2", "nginx:1", theHash, "2")
	world.facts.Containers[1].ImageDigest = digestOld

	node := newNode(t, world)
	node.replaceInstance("container-3", digestNew)
	node.addAfterInstance("container-2", digestOld, "2")

	outcome, err := composecli.Refresh(t.Context(), node.request())
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}

	if outcome.Determination != composecli.DeterminationMixed {
		t.Fatalf("determination = %q (%q), want mixed", outcome.Determination, outcome.Cause)
	}

	if outcome.Audit != composecli.AuditPartial {
		t.Errorf("audit = %q, want partial: this is an observation, not the absence of one",
			outcome.Audit)
	}

	if outcome.Quarantine {
		t.Error("an observed mixed outcome quarantined the target; nothing here is unknown")
	}

	if len(outcome.Instances) != 2 {
		t.Fatalf("instances = %d, want both in the table", len(outcome.Instances))
	}

	if !outcome.Instances[0].Refreshed || outcome.Instances[1].Refreshed {
		t.Errorf("instances = %+v, want number 1 refreshed and number 2 not", outcome.Instances)
	}

	// The two instances do not share a digest, so there is no single value history could record.
	if outcome.Digest != "" {
		t.Errorf("digest = %q, want none", outcome.Digest)
	}
}

// TestRefreshForcedKillIsUnknown: the budget expires, the process group is killed, and no amount of
// watching afterwards turns that into a known outcome — the daemon carries on with work the client
// already handed it.
func TestRefreshForcedKillIsUnknown(t *testing.T) {
	t.Parallel()

	const (
		budget = 150 * time.Millisecond
		grace  = 20 * time.Millisecond
		reap   = 20 * time.Millisecond
	)

	world := newWorld(t)
	node := newNode(t, world)
	node.script = "#!/bin/sh\nsleep 30\n"

	// The instances come back perfectly, which is the point: the observation is favorable and the
	// outcome is still unknown.
	node.replaceInstance("container-2", digestNew)

	request := node.request()
	request.Budget = budget
	request.Grace = grace
	request.Reap = reap
	request.Quiescence = composecli.Quiescence{
		Window:   50 * time.Millisecond,
		Interval: 10 * time.Millisecond,
		Stable:   3,
	}

	outcome, err := composecli.Refresh(t.Context(), request)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}

	if outcome.Determination != composecli.DeterminationUnknown {
		t.Errorf("determination = %q, want unknown", outcome.Determination)
	}

	if !outcome.Quarantine {
		t.Error("a force-killed refresh did not quarantine the target")
	}

	if outcome.Audit != composecli.AuditIndeterminate {
		t.Errorf("audit = %q, want indeterminate", outcome.Audit)
	}

	if outcome.Failure != composecli.FailureTimeout {
		t.Errorf("failure = %q, want the timeout classification", outcome.Failure)
	}
}

// TestRefreshRefusesADuplicate: the second refresh of the same target is refused outright rather
// than queued. Waiting would start it at the worst possible instant — right after the first was
// force-killed, with the daemon possibly still finishing it.
func TestRefreshRefusesADuplicate(t *testing.T) {
	t.Parallel()

	world := newWorld(t)
	node := newNode(t, world)

	request := node.request()

	release, err := request.Gate.Acquire(request.Target)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}

	defer release()

	outcome, err := composecli.Refresh(t.Context(), request)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}

	if outcome.Determination != composecli.DeterminationRefused ||
		outcome.Refusal != composecli.ReasonRefreshInFlight {
		t.Errorf("outcome = %q/%q, want a refusal naming the in-flight refresh",
			outcome.Determination, outcome.Refusal)
	}

	if node.ran() {
		t.Error("the duplicate ran the command anyway")
	}
}

// TestRefreshReportsAPreflightRefusalAsAnOutcome: a refusal is a terminal state the rest of Runhold
// records and shows, not an error every caller has to invent a rendering for.
func TestRefreshReportsAPreflightRefusalAsAnOutcome(t *testing.T) {
	t.Parallel()

	world := newWorld(t)
	world.facts.Networks = nil

	node := newNode(t, world)

	outcome, err := composecli.Refresh(t.Context(), node.request())
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}

	if outcome.Refusal != composecli.ReasonDeclaredResourceMissing {
		t.Errorf("refusal = %q, want the missing declared resource", outcome.Refusal)
	}

	if outcome.Detail == "" {
		t.Error("the refusal carries no detail, so an operator is told only a reason code")
	}

	if node.ran() {
		t.Error("a refused preflight ran the command")
	}
}

// TestRefreshRefusesWhenTheInstancesChangedUnderIt covers the gap the second check exists for: the
// preflight froze a set of containers, and by the time the command was about to run it was a
// different set. `--scale` would then be pinned to a count that is not what is deployed.
func TestRefreshRefusesWhenTheInstancesChangedUnderIt(t *testing.T) {
	t.Parallel()

	world := newWorld(t)
	node := newNode(t, world)

	// The second observation — the one taken immediately before the command — sees a container that
	// was recreated in the gap.
	node.beforeCommand = func(facts *composecli.Facts) {
		facts.Containers[0].ContainerID = "container-9"
	}

	outcome, err := composecli.Refresh(t.Context(), node.request())
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}

	if outcome.Refusal != composecli.ReasonInstancesChanged {
		t.Errorf("refusal = %q, want the changed instances", outcome.Refusal)
	}

	if node.ran() {
		t.Error("the command ran against a set of instances nobody checked")
	}
}

// TestRefreshReportsAnInterruptionAsAnError: an agent shutting down is not a verdict about the
// project, and must not be recorded as one.
func TestRefreshReportsAnInterruptionAsAnError(t *testing.T) {
	t.Parallel()

	world := newWorld(t)
	node := newNode(t, world)
	node.observeErr = context.Canceled

	outcome, err := composecli.Refresh(t.Context(), node.request())
	if err == nil {
		t.Fatalf("outcome = %+v, want an error rather than a verdict", outcome)
	}

	reason, ok := composecli.ReasonOf(err)
	if ok {
		t.Errorf("an interrupted refresh was recorded as the refusal %q", reason)
	}
}

// TestRefreshRefusesAnUnreadableDigestBeforeRunning covers the case that would otherwise cost an
// operator an acknowledgement for nothing.
//
// A container's image digest is legitimately empty when the per-image inspect failed or the image
// carries no repo digest. Discovered after `up`, that is an unknown outcome and a quarantine —
// for a refresh that may have gone perfectly. Discovered before, it is a refusal that mutated
// nothing.
func TestRefreshRefusesAnUnreadableDigestBeforeRunning(t *testing.T) {
	t.Parallel()

	world := newWorld(t)
	node := newNode(t, world)
	node.before.Containers[0].ImageDigest = ""

	outcome, err := composecli.Refresh(t.Context(), node.request())
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}

	if outcome.Refusal != composecli.ReasonDigestUnreadable {
		t.Errorf("refusal = %q, want the unreadable digest", outcome.Refusal)
	}

	if outcome.Quarantine {
		t.Error("a refusal quarantined the target; nothing ran")
	}

	if node.ran() {
		t.Error("the command ran despite having no digest to compare against")
	}
}

// TestRefreshRefusesAVolumeItCannotTellApartFromAReplacement: a volume has no ID, so a creation
// time is the only thing that distinguishes one from a new volume wearing its name. A driver that
// reports none leaves the comparison after `up` unable to see a replacement at all — which is the
// failure the comparison exists to catch, so the project is refused rather than watched blindly.
func TestRefreshRefusesAVolumeItCannotTellApartFromAReplacement(t *testing.T) {
	t.Parallel()

	world := newWorld(t)
	node := newNode(t, world)
	node.before.Volumes[0].CreatedAt = ""

	outcome, err := composecli.Refresh(t.Context(), node.request())
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}

	if outcome.Refusal != composecli.ReasonResourceIdentityUnprovable {
		t.Errorf("refusal = %q, want the unprovable identity", outcome.Refusal)
	}

	if node.ran() {
		t.Error("the command ran against a resource whose replacement would go unnoticed")
	}
}

// TestRefreshNeedsAGate: the gate is what makes a duplicate impossible, so a caller that forgot to
// build one gets an error rather than an operation with no duplicate protection.
func TestRefreshNeedsAGate(t *testing.T) {
	t.Parallel()

	world := newWorld(t)
	node := newNode(t, world)

	request := node.request()
	request.Gate = nil

	_, err := composecli.Refresh(t.Context(), request)
	if err == nil {
		t.Fatal("a refresh with no gate was allowed to run")
	}

	if node.ran() {
		t.Error("the command ran without duplicate protection")
	}
}

// TestRefreshWaitsForAHealthcheckToReport: `starting` is neither a pass nor a failure, and it is the
// one state worth waiting out — an instance that reports healthy on a later poll is a refresh that
// worked, not a mixed outcome.
func TestRefreshWaitsForAHealthcheckToReport(t *testing.T) {
	t.Parallel()

	world := newWorld(t)
	node := newNode(t, world)
	node.replaceInstance("container-2", digestNew)

	samples := 0

	node.healthOverride = func(string) composecli.Health {
		samples++

		if samples == 1 {
			return composecli.Health{Running: true, Configured: true, Status: "starting"}
		}

		return composecli.Health{Running: true, Configured: true, Status: "healthy"}
	}

	request := node.request()
	request.Wait = time.Second
	request.Poll = 5 * time.Millisecond

	outcome, err := composecli.Refresh(t.Context(), request)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}

	if outcome.Determination != composecli.DeterminationRefreshed {
		t.Errorf("determination = %q (%q), want refreshed once the healthcheck reported",
			outcome.Determination, outcome.Cause)
	}

	if samples < 2 {
		t.Errorf("health was sampled %d time(s); the wait never polled again", samples)
	}
}

// node is a fake engine plus a fake plugin: what the refresh sees before the command, what it sees
// afterwards, and a script that flips between the two by writing a marker.
type node struct {
	t      *testing.T
	world  *world
	before *composecli.Facts
	after  *composecli.Facts
	health map[string]composecli.Health

	script   string
	exitCode int
	marker   string
	argvFile string

	// beforeCommand mutates the second observation — the one taken immediately before the command
	// — so a test can change the world in the gap the re-check exists for.
	beforeCommand func(facts *composecli.Facts)
	// healthOverride answers instead of the health map, for a status that changes between polls.
	healthOverride func(containerID string) composecli.Health
	observeErr     error
	observations   int
}

func newNode(t *testing.T, world *world) *node {
	t.Helper()

	// The instance the passing world starts with runs a digest, which is what "did it move" is
	// measured against.
	world.facts.Containers[0].ImageDigest = digestOld

	// A project volume nothing declares, so it is in the snapshot on the strength of its Compose
	// labels alone: `up` creating or replacing one is a mutation whoever asked for a digest refresh
	// never asked for.
	world.facts.Volumes = []dockerclient.VolumeInfo{{
		VolumeName: "media_data",
		Driver:     "local",
		Mountpoint: "/var/lib/docker/volumes/media_data/_data",
		CreatedAt:  "2026-09-01T10:00:00Z",
		Labels: map[string]string{
			"com.docker.compose.project": "media",
			"com.docker.compose.volume":  "data",
		},
	}}

	return &node{
		t:        t,
		world:    world,
		before:   world.facts,
		after:    cloneFacts(world.facts),
		health:   map[string]composecli.Health{},
		marker:   filepath.Join(world.dir, "ran"),
		argvFile: filepath.Join(world.dir, "argv"),
	}
}

// replaceInstance is what a recreate looks like: a new container, the same Compose number, and
// whatever digest the pull landed.
func (n *node) replaceInstance(containerID, digest string) {
	n.after.Containers = n.after.Containers[:0]

	n.addAfterInstance(containerID, digest, "1")
}

func (n *node) addAfterInstance(containerID, digest, number string) {
	n.after.Containers = append(n.after.Containers, dockerclient.ContainerInfo{
		ContainerID:  containerID,
		Name:         "media-web-" + number,
		ImageRef:     "nginx:1",
		ImageDigest:  digest,
		Status:       "running",
		PlatformOS:   "linux",
		PlatformArch: "amd64",
		Labels: map[string]string{
			"com.docker.compose.project":          "media",
			"com.docker.compose.service":          "web",
			"com.docker.compose.container-number": number,
			"com.docker.compose.config-hash":      theHash,
		},
	})
}

func (n *node) ran() bool {
	_, err := os.Stat(n.marker)

	return err == nil
}

func (n *node) argv() string {
	n.t.Helper()

	raw, err := os.ReadFile(n.argvFile)
	if err != nil {
		n.t.Fatalf("read the recorded argv: %v", err)
	}

	return string(raw)
}

// request assembles the refresh, including the plugin script that stands in for the pinned Compose
// binary. The waits are short because what is under test is which branch is taken, not how long the
// production budgets are — those are constants with their own assertions.
func (n *node) request() *composecli.Request {
	n.t.Helper()

	script := n.script
	if script == "" {
		script = "#!/bin/sh\n" +
			"echo \"$@\" > " + n.argvFile + "\n" +
			"touch " + n.marker + "\n" +
			"exit " + strconv.Itoa(n.exitCode) + "\n"
	}

	n.world.opts.PluginPath = n.world.writeExecutableFile("docker-compose-run", script)

	return &composecli.Request{
		Options:    n.world.opts,
		Target:     n.world.target,
		Binding:    n.world.binding,
		Node:       &composecli.Node{Observe: n.observe, Health: n.healthOf},
		Gate:       composecli.NewGate(),
		DockerHost: "unix:///var/run/docker.sock",
		Wait:       50 * time.Millisecond,
	}
}

// observe answers with the world before the command until the plugin has run, and with the world
// after it once it has — which is the sequencing the postcondition depends on.
func (n *node) observe(context.Context) (*composecli.Facts, error) {
	if n.observeErr != nil {
		return nil, n.observeErr
	}

	n.observations++

	if n.ran() {
		return n.after, nil
	}

	facts := n.before

	// The second observation is the one taken immediately before the command.
	const beforeCommandObservation = 2

	if n.observations == beforeCommandObservation && n.beforeCommand != nil {
		facts = cloneFacts(n.before)
		n.beforeCommand(facts)
	}

	return facts, nil
}

// healthOf defaults to a running container with no healthcheck declared, which is what most images
// are: no healthcheck means there is nothing to be unhealthy about.
func (n *node) healthOf(_ context.Context, containerID string) (composecli.Health, error) {
	if n.healthOverride != nil {
		return n.healthOverride(containerID), nil
	}

	health, set := n.health[containerID]
	if set {
		return health, nil
	}

	return composecli.Health{Running: true}, nil
}

func cloneFacts(facts *composecli.Facts) *composecli.Facts {
	clone := &composecli.Facts{
		Containers: append([]dockerclient.ContainerInfo(nil), facts.Containers...),
		Networks:   append([]dockerclient.NetworkInfo(nil), facts.Networks...),
		Volumes:    append([]dockerclient.VolumeInfo(nil), facts.Volumes...),
	}

	return clone
}

// writeFile puts a file in the project directory, for the configured paths a project can carry.
func (w *world) writeFile(name, body string) {
	w.t.Helper()

	err := os.WriteFile(filepath.Join(w.dir, name), []byte(body), 0o600)
	if err != nil {
		w.t.Fatalf("write %s: %v", name, err)
	}
}

// writeExecutableFile puts a runnable script where the pinned plugin would be. Unlike the preflight
// tests' stub, this one is actually executed.
func (w *world) writeExecutableFile(name, body string) string {
	w.t.Helper()

	path := filepath.Join(w.dir, name)

	err := os.WriteFile(path, []byte(body), 0o700) //nolint:gosec // an executable test fixture
	if err != nil {
		w.t.Fatalf("write %s: %v", name, err)
	}

	return path
}

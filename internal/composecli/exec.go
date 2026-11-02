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
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/leinardi/runhold/internal/composeprobe"
	"github.com/leinardi/runhold/internal/config"
)

// The operation's time budget, in one place because the numbers only make sense relative to each
// other.
//
// They are ordered, and the order is the design: the CLI budget is the innermost, the agent's own
// action budget sits above it with room for the postcondition wait, and the controller's dispatcher
// timeout sits above that. A deadline that fired in the wrong order would report a timeout for an
// operation that was still going to finish.
const (
	// CLIBudget is how long one `compose up` may run. A cold pull of a large image over a slow link
	// is minutes, so a tight budget would kill work that was going to succeed — and a forced kill is
	// the most expensive outcome this operation has, because it is the one that resolves to unknown.
	CLIBudget = 10 * time.Minute
	// TerminateGrace is how long the process group gets to exit after SIGTERM before SIGKILL.
	TerminateGrace = 10 * time.Second
	// ReapWait bounds how long the agent waits to collect an already-killed process. A process that
	// cannot be reaped is not a reason to block the agent forever.
	ReapWait = 5 * time.Second
)

// Termination says how a child process ended.
type Termination string

const (
	// TerminationCompleted means the process exited on its own, with whatever status.
	TerminationCompleted Termination = "completed"
	// TerminationForced means Runhold killed it.
	TerminationForced Termination = "forced"
)

// FailureKind is the closed classification that goes to logs in place of the CLI's own error text.
//
// Compose's stderr is arbitrary, and it can quote the very values that must not escape — an
// interpolated environment value, a registry URL carrying credentials. No sanitizer can be trusted
// against unbounded upstream error strings, so the text is read once in memory, reduced to one of
// these, and dropped.
type FailureKind string

// Every class one invocation can be reduced to.
const (
	// FailureNone means the command exited zero.
	FailureNone FailureKind = "none"
	// FailureTimeout means Runhold killed it for exceeding its budget.
	FailureTimeout FailureKind = "timeout"
	// FailureCanceled means the caller went away — an agent shutting down, not a verdict.
	FailureCanceled FailureKind = "canceled"
	// FailureStartFailed means the process never ran at all.
	FailureStartFailed FailureKind = "start-failed"
	// FailureRegistryAuth means the registry refused the credential, or wanted one.
	FailureRegistryAuth FailureKind = "registry-auth"
	// FailureRegistryUnreachable means the registry could not be contacted.
	FailureRegistryUnreachable FailureKind = "registry-unreachable"
	// FailureImageNotFound means the reference does not exist there.
	FailureImageNotFound FailureKind = "image-not-found"
	// FailureServiceNotFound means the project does not contain the service.
	FailureServiceNotFound FailureKind = "service-not-found"
	// FailureDaemonUnreachable means the Docker endpoint did not answer.
	FailureDaemonUnreachable FailureKind = "daemon-unreachable"
	// FailureUnclassified means it failed and none of the above recognized it. Deliberately a
	// terminal answer rather than a prompt to log the text: an unrecognized error is exactly the
	// kind whose wording nobody has vetted.
	FailureUnclassified FailureKind = "unclassified"
)

// Execution is everything one invocation is allowed to leave behind.
//
// Neither stdout nor stderr is here, and that is the point rather than an omission: raw output never
// reaches a log, an audit record, a wire message, the API or the database, so the only way to keep
// that true is for it not to leave this package. What a caller needs — did it finish, what did it
// exit with, and which recognized kind of failure — is derived here and bounded by construction.
//
// None of these fields is an outcome. A non-zero exit is an *input* to the decision the caller
// makes: `up` can fail after having already recreated a container, and it can succeed without having
// changed anything, so what actually happened is settled by checking the world afterwards rather
// than by reading a status code.
type Execution struct {
	ExitCode    int
	Termination Termination
	Failure     FailureKind
}

// Indeterminate reports whether this execution's effect on the daemon is unknown.
//
// A forced kill always is, and no amount of watching afterwards changes it. Killing the client does
// not stop the daemon: a pull already in flight and a create already queued carry on regardless, and
// a container sample that looks stable only shows that nothing has changed *yet*. Reporting "failed,
// state stable" on the strength of a quiet interval is how one ambiguous timeout becomes two
// concurrent mutations, so the quiet interval is allowed to bound how long the agent waits and
// nothing more.
func (e *Execution) Indeterminate() bool {
	return e.Termination == TerminationForced
}

// Gate rejects a second Compose refresh for a target that already has one in flight.
//
// It exists because the executor serializes actions behind a mutex, so a duplicate would not be
// refused — it would *wait*, and then start at the worst possible instant: immediately after the
// first was force-killed, with the daemon possibly still finishing it. Blocking has to happen before
// the queue, not in it.
//
// This is defense in depth. The controller's dispatch lease should already have prevented the second
// dispatch; this is what holds when it did not, and it is node-local, so it also covers a second
// controller that does not know about the first.
type Gate struct {
	mu       sync.Mutex
	inFlight map[Target]bool
}

// NewGate returns an empty Gate.
func NewGate() *Gate {
	return &Gate{inFlight: map[Target]bool{}}
}

// Acquire claims a target, or refuses immediately if it is already claimed.
//
// The returned release must be called when the operation is over — including when it was force-
// killed, because the lease this backs up is the controller's, and a node-local claim that outlived
// the operation would refuse every later refresh of that service until the agent restarted.
func (g *Gate) Acquire(target Target) (release func(), err error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.inFlight[target] {
		return nil, refuse(ReasonRefreshInFlight,
			"a refresh of %q/%q is already running on this node",
			safeName(target.Project), safeName(target.Service))
	}

	g.inFlight[target] = true

	return func() {
		g.mu.Lock()
		defer g.mu.Unlock()

		delete(g.inFlight, target)
	}, nil
}

// Invocation is one allowlisted Compose command, fully specified.
type Invocation struct {
	// Plugin is the absolute path of the pinned Compose plugin.
	Plugin string
	// Project is the configured entry the argv is built from.
	Project config.ComposeProjectConfig
	// Service is the one Compose service to refresh, and Scale is the running count the preflight
	// froze. Neither is a free argv: the command is built here, from these two values and nothing
	// else.
	Service string
	Scale   int
	// DockerHost is the endpoint the agent's own SDK resolved. See childEnvironment.
	DockerHost string
	// DockerConfigDir is the operator's DOCKER_CONFIG directory, handed over as-is. Validated
	// elsewhere (composeauth) before it gets here; nothing is copied out of it.
	DockerConfigDir string
	// Budget overrides CLIBudget, and Grace and Reap override TerminateGrace and ReapWait. Zero
	// means the constant, which is what production uses; they are overridable so the escalation
	// path — a child that ignores SIGTERM and has to be killed — is reachable in a test without a
	// ten-second wall clock.
	Budget time.Duration
	Grace  time.Duration
	Reap   time.Duration
}

// grace and reap are the two escalation durations this invocation runs with.
func (inv *Invocation) grace() time.Duration {
	if inv.Grace > 0 {
		return inv.Grace
	}

	return TerminateGrace
}

func (inv *Invocation) reap() time.Duration {
	if inv.Reap > 0 {
		return inv.Reap
	}

	return ReapWait
}

// serviceNamePattern is what Compose accepts as a service name.
var serviceNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)

// upArgs builds the one command this executor runs, from the two values that may vary.
//
// The argv is pinned rather than accepted, and every flag in it is load-bearing:
//
//   - `--pull always` is the operation: re-resolve the tag against the registry.
//   - `--no-deps` keeps it to this service; `--no-build` refuses to build anything.
//   - `--scale <service>=<frozen count>` pins the replica count the preflight observed. Compose's
//     own ServiceHash excludes scale, so a file edit taking `replicas: 1 → 2` leaves the parity
//     check satisfied and an unpinned `up` would quietly create a second container — a scale change
//     dressed as a digest refresh.
//   - `--detach` so the command returns rather than streaming.
//
// Accepting caller-supplied arguments is what this replaces. A subcommand check alone would let
// `--force-recreate`, `--remove-orphans` or a different `--scale` through, and each of those turns
// this into a different operation than the one the preflight authorized.
func upArgs(inv *Invocation) ([]string, error) {
	return RefreshArgs(&inv.Project, inv.Service, inv.Scale)
}

// RefreshArgs is the argv of a Compose digest refresh, without the plugin itself.
//
// Exported because the operator has to be shown the exact command before authorizing it, and the
// only way for the dialog and the child process to agree is for both to come from here. A second
// renderer written for the UI would drift the moment either changes, and a preflight that shows a
// command other than the one that runs is worse than showing none.
func RefreshArgs(
	project *config.ComposeProjectConfig,
	service string,
	scale int,
) ([]string, error) {
	if strings.TrimSpace(service) == "" {
		return nil, refuse(ReasonNoTargetService, "the invocation names no Compose service")
	}

	// Compose's own name shape. The service is the argv's last bare positional, so a value starting
	// with `-` would land as a flag-shaped token — which is precisely the "there is no argv left to
	// widen" property this function's whole design rests on.
	if !serviceNamePattern.MatchString(service) {
		return nil, refuse(ReasonNoTargetService,
			"%q is not a Compose service name", safeName(service))
	}

	if scale < 1 {
		return nil, refuse(ReasonCLIFailed,
			"the invocation carries no frozen instance count for %q", safeName(service))
	}

	return projectArgs(project,
		"up",
		"--detach",
		"--pull", "always",
		"--no-deps",
		"--no-build",
		"--scale", service+"="+strconv.Itoa(scale),
		service,
	), nil
}

// Execute runs one invocation under the whole safety envelope: a constructed environment, a bounded
// budget, a process group that is killed as a group, and output that never leaves this function.
//
// The child is not started through exec.CommandContext, deliberately. That signals only the direct
// child, and the Compose plugin does its work through descendants — so a bare cancellation can leave
// a `compose up` still pulling and recreating long after the agent believes the operation is over.
func Execute(ctx context.Context, inv *Invocation) (*Execution, error) {
	args, err := upArgs(inv)
	if err != nil {
		return nil, err
	}

	if !filepath.IsAbs(inv.Plugin) {
		// A relative name would be resolved through the *parent's* PATH rather than the constructed
		// one, which is the plugin-resolution route the rest of this design closes deliberately:
		// letting anything but Runhold decide which binary runs as root with the Docker socket.
		return nil, refuse(ReasonCLIUnavailable,
			"the Compose plugin must be named by an absolute path")
	}

	env, err := childEnvironment(inv.DockerHost, inv.DockerConfigDir)
	if err != nil {
		return nil, err
	}

	budget := inv.Budget
	if budget == 0 {
		budget = CLIBudget
	}

	runCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()

	// exec.CommandContext is deliberately not used: it signals only the direct child, and the
	// Compose plugin does its work through descendants — so its cancellation would leave a
	// `compose up` still pulling and recreating. The budget is enforced below instead, against the
	// whole process group.
	//nolint:noctx,gosec // the group is killed explicitly; the binary is the pinned plugin at an
	// absolute path and the argv is structured
	cmd := exec.Command(inv.Plugin, args...)
	cmd.Env = env
	// The child's own working directory, so a relative path in the project's own files resolves
	// where Compose says it does rather than wherever the agent happens to be running.
	cmd.Dir = inv.Project.WorkingDir
	// Its own process group, which is what makes killing the whole tree possible at all.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	var stdout, stderr boundedBuffer

	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err = cmd.Start()
	if err != nil {
		// Never ran: there is nothing on the daemon to be uncertain about.
		return &Execution{
			ExitCode:    -1,
			Termination: TerminationCompleted,
			Failure:     FailureStartFailed,
		}, nil
	}

	return wait(runCtx, inv, cmd, &stderr), nil
}

// wait runs the child to completion, or kills its group when the budget expires.
func wait(
	ctx context.Context,
	inv *Invocation,
	cmd *exec.Cmd,
	stderr *boundedBuffer,
) *Execution {
	done := make(chan error, 1)
	// exited closes once Wait returns. A forced termination only needs to know the process is gone,
	// not the error of a process it killed, so terminate watches this rather than done.
	exited := make(chan struct{})

	go func() {
		done <- cmd.Wait()

		close(exited)
	}()

	select {
	case err := <-done:
		exitCode := exitCodeOf(err)

		return &Execution{
			ExitCode:    exitCode,
			Termination: TerminationCompleted,
			Failure:     classify(exitCode, stderr.Bytes()),
		}

	case <-ctx.Done():
		terminate(inv, cmd, exited)

		failure := FailureTimeout
		if errors.Is(ctx.Err(), context.Canceled) {
			failure = FailureCanceled
		}

		// The exit status of a process we killed says nothing about what it did, so it is not
		// reported as one. What matters is that this is a forced termination, which is permanently
		// indeterminate — see Execution.Indeterminate.
		return &Execution{
			ExitCode:    -1,
			Termination: TerminationForced,
			Failure:     failure,
		}
	}
}

// terminate signals the whole process group, gives it a bounded grace period, then kills it, then
// stops waiting.
//
// Every step is bounded because none of them is guaranteed: a process in uninterruptible sleep will
// not die on SIGKILL either, and an agent that waited forever for it would have turned one stuck
// refresh into a stuck agent.
func terminate(inv *Invocation, cmd *exec.Cmd, exited <-chan struct{}) {
	signalGroup(cmd, syscall.SIGTERM)

	select {
	case <-exited:
		return
	case <-time.After(inv.grace()):
	}

	signalGroup(cmd, syscall.SIGKILL)

	select {
	case <-exited:
	case <-time.After(inv.reap()):
	}
}

// signalGroup sends a signal to the child's whole process group.
//
// The negative PID is the entire point: signaling the process alone leaves the plugin's own
// descendants running, which is the case this exists for.
func signalGroup(cmd *exec.Cmd, sig syscall.Signal) {
	if cmd.Process == nil {
		return
	}

	// Errors are deliberately not surfaced: by the time this runs the group may already be gone,
	// which is the outcome being asked for.
	_ = syscall.Kill(-cmd.Process.Pid, sig)
}

func exitCodeOf(err error) int {
	if err == nil {
		return 0
	}

	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return exitErr.ExitCode()
	}

	return -1
}

// childPath is the PATH the child is given. Fixed, so nothing the agent's own environment carries
// can decide which binary a helper resolves to.
const childPath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

// childEnvironment builds the entire environment of a Compose child process.
//
// Nothing is inherited, and two variables explain why that is not paranoia. `COMPOSE_FILE` and
// `COMPOSE_PROFILES` in the agent's own environment would silently redirect the operation to another
// project or another set of services; `DOCKER_CONTEXT` would send it to another daemon entirely.
// Both are exactly the kind of ambient state a mutation must not depend on.
//
// `DOCKER_HOST` is the dangerous exception, and the fix is to set it rather than drop it. The agent's
// SDK is built from the environment, so it may be talking to a non-default socket; a child left to
// its own defaults would use the standard one and mutate a different engine than the one Runhold
// inspected. Making them the same daemon by construction also removes the need to compare daemon
// identities — which the CLI allowlist could not do anyway, since none of the allowed subcommands
// reports one and widening it to `docker info` would reintroduce exactly the surface the allowlist
// removes.
//
// Only `unix://` is supported. Reconstructing an arbitrary TCP or TLS endpoint and its material for
// a child process is post-v0.6 work, and a refresh that quietly fell back to the default socket
// instead would be the worst available answer.
func childEnvironment(dockerHost, dockerConfigDir string) ([]string, error) {
	// The same rule capability reporting advertises against, not a second copy of it. These are the
	// two ends of one contract — capability says a project is eligible, execution refuses — and two
	// copies would eventually disagree, producing either a refresh offered and then refused or a
	// refusal for an endpoint capability called fine.
	host := strings.TrimSpace(dockerHost)

	err := composeprobe.ProbeDaemonEndpoint(host)
	if err != nil {
		return nil, refuse(ReasonDaemonEndpointUnsupported,
			"this agent's Docker endpoint cannot be reproduced for a child process")
	}

	env := []string{
		"PATH=" + childPath,
		"DOCKER_HOST=" + host,
	}

	// Handed over as-is, never copied: the credential is the operator's and stays where they put it.
	// The directory is validated as data before it gets here (composeauth), because the Docker CLI
	// treats a config file as instructions.
	if dockerConfigDir != "" {
		env = append(env, "DOCKER_CONFIG="+dockerConfigDir)
	}

	return env, nil
}

// classify reduces one failed invocation to a class, reading the CLI's own text once and keeping
// none of it.
//
// The patterns are matched case-insensitively against a bounded buffer, and only the resulting class
// and the exit code ever leave. An unrecognized failure is `unclassified` rather than a prompt to
// log the text: an error nobody has seen before is exactly the one whose wording nobody has vetted.
func classify(exitCode int, stderr []byte) FailureKind {
	if exitCode == 0 {
		return FailureNone
	}

	text := strings.ToLower(string(stderr))

	// The daemon set is evaluated first, and the order is the fix rather than a preference: the CLI's
	// own text when the socket goes away mid-`up` is "error during connect: … dial unix
	// /var/run/docker.sock: connect: connection refused", which the registry patterns would claim.
	// The raw text is deliberately dropped, so this class is the only signal an operator gets — and
	// being sent to look at a registry when their daemon restarted is the wrong place entirely.
	for _, known := range []struct {
		kind     FailureKind
		patterns []string
	}{
		{FailureDaemonUnreachable, []string{
			"cannot connect to the docker daemon", "is the docker daemon running",
			"permission denied while trying to connect", "error during connect",
		}},
		{FailureRegistryAuth, []string{
			"unauthorized", "authentication required", "denied: requested access",
			"no basic auth credentials", "login required",
		}},
		{FailureImageNotFound, []string{
			"manifest unknown", "not found: manifest", "repository does not exist",
			"no such image",
		}},
		{FailureRegistryUnreachable, []string{
			"no such host", "connection refused", "i/o timeout", "tls handshake timeout",
			"temporary failure in name resolution",
		}},
		{FailureServiceNotFound, []string{
			"no such service", "is not defined in", "no service named",
		}},
	} {
		for _, pattern := range known.patterns {
			if strings.Contains(text, pattern) {
				return known.kind
			}
		}
	}

	return FailureUnclassified
}

// boundedBuffer keeps at most composeprobe.MaxOutputBytes and silently drops the rest.
//
// Bounded rather than complete because the size of a CLI's output is not Runhold's to decide: an
// unbounded read means an agent's memory is chosen by whatever a project's files make Compose print.
// Truncation costs nothing here — the buffer exists to be classified, not to be read.
type boundedBuffer struct {
	buf bytes.Buffer
}

func (b *boundedBuffer) Write(data []byte) (int, error) {
	room := composeprobe.MaxOutputBytes - b.buf.Len()
	if room > 0 {
		if len(data) < room {
			room = len(data)
		}

		_, err := b.buf.Write(data[:room])
		if err != nil {
			return 0, fmt.Errorf("buffer compose output: %w", err)
		}
	}

	// The writer is told everything was taken. Reporting a short write would make the child's own
	// stdio fail, which turns a bound Runhold chose into an error the operator sees.
	return len(data), nil
}

func (b *boundedBuffer) Bytes() []byte {
	return b.buf.Bytes()
}

// Quiescence is how long the agent watches after a forced kill before giving up on the daemon
// settling, and what counts as settled.
//
// It bounds waiting; it never establishes an outcome. See Execution.Indeterminate for why a quiet
// interval cannot mean the daemon finished.
type Quiescence struct {
	// Window is the total time to watch.
	Window time.Duration
	// Interval is how often to sample.
	Interval time.Duration
	// Stable is how many consecutive identical samples count as settled.
	Stable int
}

// DefaultQuiescence is the milestone's fixed policy: a minute of watching, judged over three
// consecutive five-second samples.
func DefaultQuiescence() Quiescence {
	const (
		window   = 60 * time.Second
		interval = 5 * time.Second
		stable   = 3
	)

	return Quiescence{Window: window, Interval: interval, Stable: stable}
}

// Wait samples until the fingerprint stops changing, the window expires, or the caller goes away.
//
// The boolean says only whether things stopped moving within the window. It is not an outcome: a
// caller that turned "settled" into "the refresh failed cleanly" would be claiming the daemon
// finished, which nothing here can establish.
func (q Quiescence) Wait(ctx context.Context, sample func(context.Context) (string, error)) bool {
	// Guarded rather than trusted: a non-positive interval busy-loops for the whole window, and a
	// non-positive stable count would make the very first sample "settled" — which is the opposite
	// of the policy this type documents.
	defaults := DefaultQuiescence()

	if q.Window <= 0 {
		q.Window = defaults.Window
	}

	if q.Interval <= 0 {
		q.Interval = defaults.Interval
	}

	if q.Stable < 1 {
		q.Stable = defaults.Stable
	}

	deadline := time.Now().Add(q.Window)

	var (
		previous string
		seen     int
		first    = true
	)

	for time.Now().Before(deadline) {
		fingerprint, err := sample(ctx)
		if err != nil {
			// A sample that could not be taken is not a stable sample; the run of identical answers
			// starts again rather than being carried across a gap.
			seen = 0
			first = true
		} else {
			if !first && fingerprint == previous {
				seen++
			} else {
				seen = 1
			}

			previous = fingerprint
			first = false

			if seen >= q.Stable {
				return true
			}
		}

		select {
		case <-ctx.Done():
			return false
		case <-time.After(q.Interval):
		}
	}

	return false
}

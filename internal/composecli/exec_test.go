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
	"syscall"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/composecli"
	"github.com/leinardi/runhold/internal/config"
)

// TestGateRefusesADuplicateRatherThanQueueingIt covers the reason this gate exists at all.
//
// The executor serializes actions behind a mutex, so a duplicate refresh would not be refused there
// — it would wait, and then start immediately after the first was force-killed, with the daemon
// possibly still finishing it. Blocking has to happen before the queue.
func TestGateRefusesADuplicateRatherThanQueueingIt(t *testing.T) {
	t.Parallel()

	gate := composecli.NewGate()
	target := composecli.Target{Project: "media", Service: "web"}

	release, err := gate.Acquire(target)
	if err != nil {
		t.Fatalf("first acquire: %v", err)
	}

	// Immediately, not after a wait: the assertion is that this returns at all.
	_, err = gate.Acquire(target)

	reason, ok := composecli.ReasonOf(err)
	if !ok || reason != composecli.ReasonRefreshInFlight {
		t.Errorf("reason = %q, want the in-flight refusal (%v)", reason, err)
	}

	// Another service on the same node is a different operation and is not blocked by this one.
	otherRelease, err := gate.Acquire(composecli.Target{Project: "media", Service: "db"})
	if err != nil {
		t.Errorf("a different service was refused: %v", err)
	} else {
		otherRelease()
	}

	release()

	// Released, including after a forced kill — a node-local claim that outlived the operation would
	// refuse every later refresh of that service until the agent restarted.
	release2, err := gate.Acquire(target)
	if err != nil {
		t.Fatalf("acquire after release: %v", err)
	}

	release2()
}

// TestChildEnvironmentIsConstructedAndPinned: nothing is inherited, and the daemon endpoint is set
// rather than dropped.
func TestChildEnvironmentIsConstructedAndPinned(t *testing.T) {
	// Not parallel: it sets process environment, which is what the "inherits nothing" half is about.
	t.Setenv("COMPOSE_FILE", "/somewhere/else/compose.yaml")
	t.Setenv("COMPOSE_PROFILES", "everything")
	t.Setenv("DOCKER_CONTEXT", "another-daemon")
	t.Setenv("HOME", "/root")
	// A DOCKER_HOST in the agent's own environment that disagrees with what its Docker client
	// actually resolved: the child must follow the client, not the variable.
	t.Setenv("DOCKER_HOST", "tcp://somewhere-else:2376")

	env := runEnvironment(t, "unix:///run/user/1000/docker.sock", "/etc/runhold/docker")

	// The endpoint is the agent's own, not the default one: a child left to its defaults would
	// mutate a different engine than the one Runhold inspected.
	if env["DOCKER_HOST"] != "unix:///run/user/1000/docker.sock" {
		t.Errorf("DOCKER_HOST = %q, want the agent's own socket", env["DOCKER_HOST"])
	}

	if env["DOCKER_CONFIG"] != "/etc/runhold/docker" {
		t.Errorf("DOCKER_CONFIG = %q, want the operator's directory", env["DOCKER_CONFIG"])
	}

	if env["PATH"] == "" {
		t.Error("PATH is unset, so the child resolves nothing")
	}

	for _, inherited := range []string{"COMPOSE_FILE", "COMPOSE_PROFILES", "DOCKER_CONTEXT", "HOME"} {
		if _, present := env[inherited]; present {
			t.Errorf("%s was inherited; the child's environment is meant to be constructed",
				inherited)
		}
	}
}

// TestChildEnvironmentRefusesAnEndpointItCannotPin: falling back to the default socket would be the
// worst available answer — it would mutate an engine nobody checked.
func TestChildEnvironmentRefusesAnEndpointItCannotPin(t *testing.T) {
	t.Parallel()

	for _, host := range []string{"", "tcp://10.0.0.1:2376", "ssh://node", "unix://"} {
		_, err := composecli.Execute(t.Context(), &composecli.Invocation{
			Plugin:     "/nonexistent",
			Project:    config.ComposeProjectConfig{ProjectName: "media", WorkingDir: t.TempDir()},
			Service:    "web",
			Scale:      1,
			DockerHost: host,
		})

		reason, ok := composecli.ReasonOf(err)
		if !ok || reason != composecli.ReasonDaemonEndpointUnsupported {
			t.Errorf("host %q: reason = %q, want the unsupported-endpoint refusal (%v)",
				host, reason, err)
		}
	}
}

// TestExecuteBuildsTheOnlyCommandItMayRun: the command is constructed here from the service and the
// frozen count, so there is no argv for a caller to widen. A subcommand check alone would have let
// --force-recreate, --remove-orphans, a different --scale, or a full `config` render through, and
// each of those is a different operation than the one the preflight authorized.
func TestExecuteBuildsTheOnlyCommandItMayRun(t *testing.T) {
	argv := recordArgv(t, "web", 2)

	joined := strings.Join(argv, " ")

	for _, want := range []string{
		"--project-name media",
		"up --detach --pull always --no-deps --no-build --scale web=2 web",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("argv %q is missing %q", joined, want)
		}
	}

	// The two that would turn a digest refresh into something else, and the render that would
	// resolve every environment value and file-backed secret the project references.
	for _, forbidden := range []string{"--force-recreate", "--remove-orphans", "--format", "config"} {
		if strings.Contains(joined, forbidden) {
			t.Errorf("argv %q carries %q", joined, forbidden)
		}
	}
}

// TestExecuteRefusesAnIncompleteInvocation: a missing service or an unfrozen count is not something
// to guess a default for — the count in particular is the one Compose's own config hash excludes,
// so an unpinned `up` would quietly change the replica count.
func TestExecuteRefusesAnIncompleteInvocation(t *testing.T) {
	t.Parallel()

	cases := map[string]composecli.Invocation{
		"no service":       {Service: "", Scale: 1},
		"no frozen count":  {Service: "web", Scale: 0},
		"a negative count": {Service: "web", Scale: -1},
	}

	for name, invocation := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			invocation.Plugin = "/nonexistent"
			invocation.Project = config.ComposeProjectConfig{
				ProjectName: "media",
				WorkingDir:  t.TempDir(),
			}
			invocation.DockerHost = "unix:///var/run/docker.sock"

			_, err := composecli.Execute(t.Context(), &invocation)

			_, ok := composecli.ReasonOf(err)
			if !ok {
				t.Errorf("error %v is not a refusal", err)
			}
		})
	}
}

// TestExecuteRefusesAServiceNameThatIsNotOne: the service is the argv's last bare positional, so a
// value starting with `-` would land as a flag-shaped token — against the very property the built
// argv exists to guarantee.
func TestExecuteRefusesAServiceNameThatIsNotOne(t *testing.T) {
	t.Parallel()

	for _, service := range []string{"--force-recreate", "-v", "web service", "web/api"} {
		_, err := composecli.Execute(t.Context(), &composecli.Invocation{
			Plugin:     "/usr/bin/true",
			Project:    config.ComposeProjectConfig{ProjectName: "media", WorkingDir: t.TempDir()},
			Service:    service,
			Scale:      1,
			DockerHost: "unix:///var/run/docker.sock",
		})

		reason, ok := composecli.ReasonOf(err)
		if !ok || reason != composecli.ReasonNoTargetService {
			t.Errorf("service %q: reason = %q, want a refusal (%v)", service, reason, err)
		}
	}
}

// TestExecuteRefusesAPluginItDidNotResolve: a relative name is resolved through the *parent's* PATH
// rather than the constructed one, which is the plugin-resolution route the rest of this design
// closes deliberately — it decides which binary runs as root with the Docker socket.
func TestExecuteRefusesAPluginItDidNotResolve(t *testing.T) {
	t.Parallel()

	_, err := composecli.Execute(t.Context(), &composecli.Invocation{
		Plugin:     "docker-compose",
		Project:    config.ComposeProjectConfig{ProjectName: "media", WorkingDir: t.TempDir()},
		Service:    "web",
		Scale:      1,
		DockerHost: "unix:///var/run/docker.sock",
	})

	reason, ok := composecli.ReasonOf(err)
	if !ok || reason != composecli.ReasonCLIUnavailable {
		t.Errorf("reason = %q, want the unusable-plugin refusal (%v)", reason, err)
	}
}

// Every test below this line forks a child, and none of them is parallel.
//
// Writing an executable and exec'ing it from a process that is forking concurrently hits ETXTBSY:
// the other fork inherits the write descriptor for the instant before its own exec. That is a
// property of the test binary rather than of anything under test, and Go pauses every parallel test
// until the sequential ones finish -- so keeping these sequential removes the race outright.

// TestExecuteReportsACleanRun: a completed process is a completed process, whatever it exited with.
func TestExecuteReportsACleanRun(t *testing.T) {
	result := execute(t, "exit 0\n", 0)

	if result.Termination != composecli.TerminationCompleted || result.ExitCode != 0 {
		t.Errorf("result = %+v, want a clean completion", result)
	}

	if result.Failure != composecli.FailureNone {
		t.Errorf("failure = %q, want none", result.Failure)
	}

	if result.Indeterminate() {
		t.Error("a process that exited on its own left a knowable state")
	}
}

// TestExecuteClassifiesAFailureWithoutKeepingItsText: the CLI's own error text can quote an
// interpolated environment value or a registry URL carrying credentials, so it is read once, reduced
// to a class, and dropped. Execution carries no stream at all, which is what makes that checkable.
func TestExecuteClassifiesAFailureWithoutKeepingItsText(t *testing.T) {
	cases := []struct {
		name   string
		stderr string
		want   composecli.FailureKind
	}{
		{
			"registry auth",
			"Error response from daemon: unauthorized",
			composecli.FailureRegistryAuth,
		},
		{"image not found", "manifest unknown", composecli.FailureImageNotFound},
		{"registry unreachable", "dial tcp: no such host", composecli.FailureRegistryUnreachable},
		{"service not found", "no such service: web", composecli.FailureServiceNotFound},
		{
			"daemon unreachable",
			"Cannot connect to the Docker daemon at unix:///var/run/docker.sock",
			composecli.FailureDaemonUnreachable,
		},
		{"anything else", "something nobody has vetted", composecli.FailureUnclassified},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			// The secret is in the stderr the plugin prints; nothing in Execution may carry it.
			script := "echo '" + testCase.stderr + " token=SUPERSECRET' >&2\nexit 1\n"

			result := execute(t, script, 0)

			if result.Failure != testCase.want {
				t.Errorf("failure = %q, want %q", result.Failure, testCase.want)
			}

			if result.ExitCode != 1 {
				t.Errorf("exit code = %d, want the CLI's own", result.ExitCode)
			}
		})
	}
}

// TestExecuteKillsTheWholeProcessGroup is the case exec.CommandContext does not cover: it signals
// only the direct child, and the Compose plugin works through descendants — so a bare cancellation
// can leave a `compose up` still pulling and recreating after the agent believes it is over.
func TestExecuteKillsTheWholeProcessGroup(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "grandchild.pid")

	// A descendant that outlives its parent unless the whole group is signaled.
	script := "sleep 300 &\n" +
		"echo $! > " + pidFile + "\n" +
		"sleep 300\n"

	const budget = 300 * time.Millisecond

	result := execute(t, script, budget)

	if result.Termination != composecli.TerminationForced {
		t.Fatalf("termination = %q, want a forced kill", result.Termination)
	}

	// A forced kill is permanently indeterminate: killing the client does not stop the daemon, and
	// no amount of watching afterwards can establish what it did.
	if !result.Indeterminate() {
		t.Error("a forced kill was reported as a knowable outcome")
	}

	if result.Failure != composecli.FailureTimeout {
		t.Errorf("failure = %q, want the timeout class", result.Failure)
	}

	pid := readPID(t, pidFile)

	// Signal 0 tests for existence. The descendant must be gone, not merely orphaned.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if syscall.Kill(pid, 0) != nil {
			return
		}

		time.Sleep(20 * time.Millisecond)
	}

	t.Errorf("the plugin's descendant (pid %d) survived the kill", pid)
}

// TestExecuteEscalatesToSIGKILL covers the half of "kill the process group" that SIGTERM alone does
// not reach: a child that ignores it. Without the escalation a refresh that hung would leave the
// plugin running while the agent reported the operation over.
func TestExecuteEscalatesToSIGKILL(t *testing.T) {
	// `trap '' TERM` makes the shell ignore SIGTERM outright, so only the SIGKILL that follows the
	// grace period can end this.
	script := "trap '' TERM\nwhile true; do sleep 0.05; done\n"

	const budget = 200 * time.Millisecond

	start := time.Now()
	result := execute(t, script, budget)
	elapsed := time.Since(start)

	if result.Termination != composecli.TerminationForced {
		t.Fatalf("termination = %q, want a forced kill", result.Termination)
	}

	if !result.Indeterminate() {
		t.Error("a forced kill was reported as a knowable outcome")
	}

	// It had to outlive the grace period — proof the SIGTERM was ignored and the SIGKILL is what
	// ended it, rather than the first signal happening to work.
	if elapsed < budget+200*time.Millisecond {
		t.Errorf("it ended after %s, too soon to have gone through the grace period", elapsed)
	}
}

// TestExecuteReportsAStartFailureAsKnowable: a process that never ran left nothing on the daemon to
// be uncertain about, so it must not be reported as indeterminate — that would quarantine a target
// over an operation that provably did not happen.
func TestExecuteReportsAStartFailureAsKnowable(t *testing.T) {
	dir := t.TempDir()

	result, err := composecli.Execute(t.Context(), &composecli.Invocation{
		Plugin:     filepath.Join(dir, "not-a-binary"),
		Project:    config.ComposeProjectConfig{ProjectName: "media", WorkingDir: dir},
		Service:    "web",
		Scale:      1,
		DockerHost: "unix:///var/run/docker.sock",
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}

	if result.Failure != composecli.FailureStartFailed || result.Indeterminate() {
		t.Errorf("result = %+v, want a knowable start failure", result)
	}
}

// TestQuiescenceBoundsWaitingWithoutEstablishingAnything: the window says when to stop watching, and
// nothing more. A stable sample only shows that nothing has changed yet.
func TestQuiescenceBoundsWaitingWithoutEstablishingAnything(t *testing.T) {
	t.Parallel()

	quiescence := composecli.Quiescence{
		Window:   time.Second,
		Interval: time.Millisecond,
		Stable:   3,
	}

	t.Run("settles when the samples stop changing", func(t *testing.T) {
		t.Parallel()

		if !quiescence.Wait(t.Context(), func(context.Context) (string, error) {
			return "same", nil
		}) {
			t.Error("identical samples did not count as settled")
		}
	})

	t.Run("gives up when they keep changing", func(t *testing.T) {
		t.Parallel()

		var calls int

		if quiescence.Wait(t.Context(), func(context.Context) (string, error) {
			calls++

			return strconv.Itoa(calls), nil
		}) {
			t.Error("changing samples were reported as settled")
		}
	})

	t.Run("a sample that could not be taken breaks the run", func(t *testing.T) {
		t.Parallel()

		// Otherwise a gap in observation would be bridged by the answers either side of it, which is
		// exactly the inference this whole mechanism refuses to make.
		if quiescence.Wait(t.Context(), func(context.Context) (string, error) {
			return "", errCLIFailed
		}) {
			t.Error("an unobservable target was reported as settled")
		}
	})
}

// --- helpers ----------------------------------------------------------------------------------

// execute runs a shell script as though it were the pinned plugin. The script stands in for Compose:
// what is under test is the envelope around it, not Compose itself.
func execute(t *testing.T, script string, budget time.Duration) *composecli.Execution {
	t.Helper()

	dir := t.TempDir()
	plugin := filepath.Join(dir, "docker-compose")

	writeExecutable(t, plugin, "#!/bin/sh\n"+script)

	result, err := composecli.Execute(t.Context(), &composecli.Invocation{
		Plugin:     plugin,
		Project:    config.ComposeProjectConfig{ProjectName: "media", WorkingDir: dir},
		Service:    "web",
		Scale:      1,
		DockerHost: "unix:///var/run/docker.sock",
		Budget:     budget,
		// Short enough that a child ignoring SIGTERM is escalated within a test's patience.
		Grace: 200 * time.Millisecond,
		Reap:  200 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}

	return result
}

// recordArgv runs a plugin that writes its own argv and returns it. What the child was actually
// invoked with is the only honest way to check a command built by construction.
func recordArgv(t *testing.T, service string, scale int) []string {
	t.Helper()

	dir := t.TempDir()
	plugin := filepath.Join(dir, "docker-compose")
	out := filepath.Join(dir, "argv.txt")

	writeExecutable(t, plugin, "#!/bin/sh\nprintf '%s\\n' \"$@\" > "+out+"\n")

	_, err := composecli.Execute(t.Context(), &composecli.Invocation{
		Plugin:     plugin,
		Project:    config.ComposeProjectConfig{ProjectName: "media", WorkingDir: dir},
		Service:    service,
		Scale:      scale,
		DockerHost: "unix:///var/run/docker.sock",
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}

	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read the recorded argv: %v", err)
	}

	var argv []string

	for line := range strings.SplitSeq(string(raw), "\n") {
		if line != "" {
			argv = append(argv, line)
		}
	}

	return argv
}

// writeExecutable writes a script and marks it runnable. Two steps rather than one because a
// world-readable executable write is flagged; the mode is set afterwards.
func writeExecutable(t *testing.T, path, body string) {
	t.Helper()

	err := os.WriteFile(path, []byte(body), 0o600)
	if err != nil {
		t.Fatalf("write plugin: %v", err)
	}

	err = os.Chmod(path, 0o700)
	if err != nil {
		t.Fatalf("mark plugin executable: %v", err)
	}
}

// runEnvironment reads back the environment a child actually receives, by running a plugin that
// prints it. Reading it from the child rather than from a helper is the point: what matters is what
// the process gets.
func runEnvironment(t *testing.T, dockerHost, dockerConfigDir string) map[string]string {
	t.Helper()

	dir := t.TempDir()
	plugin := filepath.Join(dir, "docker-compose")
	out := filepath.Join(dir, "env.txt")

	writeExecutable(t, plugin, "#!/bin/sh\nenv > "+out+"\n")

	_, err := composecli.Execute(t.Context(), &composecli.Invocation{
		Plugin:          plugin,
		Project:         config.ComposeProjectConfig{ProjectName: "media", WorkingDir: dir},
		Service:         "web",
		Scale:           1,
		DockerHost:      dockerHost,
		DockerConfigDir: dockerConfigDir,
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}

	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read the child's environment: %v", err)
	}

	env := map[string]string{}

	for line := range strings.SplitSeq(string(raw), "\n") {
		name, value, found := strings.Cut(line, "=")
		if found {
			env[name] = value
		}
	}

	return env
}

func readPID(t *testing.T, path string) int {
	t.Helper()

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read the descendant's pid: %v", err)
	}

	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatalf("parse the descendant's pid %q: %v", raw, err)
	}

	return pid
}

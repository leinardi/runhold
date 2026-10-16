//go:build integration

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

package integration_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	rawdocker "github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/agent/termsession"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const (
	// teardownSleeper is the command the fixture container runs as PID 1, and the only process a
	// container whose sessions have all ended may hold.
	teardownSleeper = "sleep 3600"
	// shellGoneWait bounds how long a test waits for an ended session's processes to disappear:
	// the agent's teardown budget, and a margin for the daemon to reap them.
	shellGoneWait = 15 * time.Second
)

// TestTerminal_StopLeavesNoShell drives the agent's session manager against a real engine: however
// far a session got when the stop came — before its exec, while it was being created, during the
// probe, or with a foreground program running in the shell — nothing of it is left in the
// container afterwards.
func TestTerminal_StopLeavesNoShell(t *testing.T) {
	requireCluster(t)

	svcID := deployService(
		t,
		cluster,
		"term-teardown-sleep",
		alpineImage,
		deployOpts{cmd: strings.Fields(teardownSleeper)},
	)
	containerID := waitContainerID(t, cluster, svcID)

	dockerCli, err := dockerclient.NewWithHost(cluster.Manager.DockerHost)
	require.NoError(t, err)
	t.Cleanup(func() { _ = dockerCli.Close() })

	top := clusterClient(t)
	mgr := termsession.New(dockerCli)

	// Each delay lands the stop at a different point of the negotiation: at once, during the exec
	// create and attach, during the probe, and after the shell is up.
	for _, delay := range []time.Duration{0, 20 * time.Millisecond, 100 * time.Millisecond, 400 * time.Millisecond} {
		t.Run("stop after "+delay.String(), func(subT *testing.T) {
			ends := startTeardownSession(subT, mgr, containerID, "")

			time.Sleep(delay) // a real elapsed window: it places the stop, and waits for nothing

			mgr.StopAll()

			end := awaitTeardownEnd(subT, ends)
			assert.Contains(subT, []wire.ProcessOutcome{wire.ProcessExited, wire.ProcessNotStarted},
				end.ProcessOutcome, "a stopped session's process is gone or never started")

			requireOnlySleeper(subT, top, containerID)
		})
	}

	// A program in the foreground does not read the end-of-transmission, so this one needs the
	// hangup that finds the session by its marker.
	t.Run("stop with a foreground program", func(subT *testing.T) {
		sessionID := uuid.NewString()
		ends := startTeardownSession(subT, mgr, containerID, sessionID)

		mgr.Input(sessionID, []byte("sleep 600\n"))

		ok := poll(subT, shellGoneWait, func() bool {
			return slices.Contains(containerCommands(subT, top, containerID), "sleep 600")
		})
		require.True(subT, ok, "the foreground program never started")

		mgr.Stop(sessionID)

		end := awaitTeardownEnd(subT, ends)
		assert.Equal(subT, wire.ProcessExited, end.ProcessOutcome)

		requireOnlySleeper(subT, top, containerID)
	})
}

// startTeardownSession starts a session and returns the channel its terminal.end arrives on. Given
// a sessionID, it waits for the shell, because the caller is going to type into it; without one it
// uses a fresh ID and returns at once, so that a stop can land during the negotiation.
func startTeardownSession(
	t *testing.T,
	mgr *termsession.Manager,
	containerID, sessionID string,
) <-chan wire.TerminalEndPayload {
	t.Helper()

	waitForShell := sessionID != ""
	if sessionID == "" {
		sessionID = uuid.NewString()
	}

	ends := make(chan wire.TerminalEndPayload, 1)
	started := make(chan struct{})

	var once sync.Once

	mgr.Start(context.Background(), sessionID, containerID, wire.TerminalStartParams{
		Candidates: []string{"/bin/ash", "/bin/sh"},
		Cols:       80,
		Rows:       24,
	}, func(msgType wire.MessageType, payload any) error {
		if msgType == wire.TypeTerminalStarted {
			once.Do(func() { close(started) })
		}

		if end, isEnd := payload.(wire.TerminalEndPayload); isEnd {
			ends <- end
		}

		return nil
	})

	if waitForShell {
		select {
		case <-started:
		case <-time.After(shellGoneWait):
			t.Fatal("the session's shell never started")
		}
	}

	return ends
}

func awaitTeardownEnd(t *testing.T, ends <-chan wire.TerminalEndPayload) wire.TerminalEndPayload {
	t.Helper()

	select {
	case end := <-ends:
		return end
	case <-time.After(shellGoneWait):
		t.Fatal("no terminal.end within the teardown budget")

		return wire.TerminalEndPayload{}
	}
}

// requireOnlySleeper waits for the container to hold nothing but its own PID 1. A defunct entry is
// not a process left running: the fixture's PID 1 is a sleep, which never reaps the orphans a
// hangup leaves it, so a killed foreground program can linger there as a zombie.
func requireOnlySleeper(t *testing.T, top *rawdocker.Client, containerID string) {
	t.Helper()

	var commands []string

	ok := poll(t, shellGoneWait, func() bool {
		commands = slices.DeleteFunc(
			containerCommands(t, top, containerID),
			func(command string) bool {
				return strings.Contains(command, "<defunct>")
			},
		)

		return slices.Equal(commands, []string{teardownSleeper})
	})
	require.True(t, ok, "processes left in the container: %q", commands)
}

// containerCommands is the command column of docker top.
func containerCommands(t *testing.T, top *rawdocker.Client, containerID string) []string {
	t.Helper()

	result, err := top.ContainerTop(t.Context(), containerID, rawdocker.ContainerTopOptions{})
	require.NoError(t, err, "docker top")

	// ps names the column CMD or COMMAND, depending on which ps the daemon's host has.
	column := slices.IndexFunc(result.Titles, func(title string) bool {
		return title == "CMD" || title == "COMMAND"
	})
	require.GreaterOrEqual(t, column, 0, "docker top titles %q carry no command", result.Titles)

	commands := make([]string, 0, len(result.Processes))
	for _, process := range result.Processes {
		commands = append(commands, process[column])
	}

	return commands
}

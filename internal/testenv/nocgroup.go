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

package testenv

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	dockerclient "github.com/moby/moby/client"

	runholddocker "github.com/leinardi/runhold/internal/dockerclient"
)

const (
	noCgroupReadyWait = 60 * time.Second
	noCgroupStopWait  = 20 * time.Second
	// noCgroupLogTail is how much of the daemon's log an unavailable fixture quotes.
	noCgroupLogTail = 2048
)

// ErrFixtureUnavailable reports that a fixture cannot run on this host. The error names why, so a
// test can skip with the reason, or fail with it when the fixture was required.
var ErrFixtureUnavailable = errors.New("fixture unavailable")

// Engine is a throwaway Docker engine a test drives directly, outside the cluster.
type Engine struct {
	// DockerHost is the engine's unix:// address.
	DockerHost string

	cmd *exec.Cmd
	dir string
	log *slog.Logger
}

// StartNoCgroupEngine starts a throwaway rootless engine that reports `CgroupDriver: none`.
//
// It is the host's own dockerd-rootless.sh with the cgroupfs driver: a rootless engine that does
// not use systemd reports `none`, the answer the agent cannot confirm per-container accounting
// from. Measured on this setup, its containers do still get a cgroup of their own, because the
// user's cgroup is writable; what it reproduces is the signal the agent keys on, not engine-wide
// figures (edge-cases.md §15.17). The engine's own answer is checked before it is handed out, so a
// host whose rootless engine reports something else is unavailable rather than a false pass.
//
// The engine needs no privilege and no change to the host's security policy. It returns
// ErrFixtureUnavailable, with the reason, when the rootless tooling is missing or the engine does
// not come up reporting `none`. Stop it with Stop.
func StartNoCgroupEngine(ctx context.Context, log *slog.Logger) (*Engine, error) {
	for _, tool := range []string{"dockerd-rootless.sh", "rootlesskit", "newuidmap"} {
		_, lookErr := exec.LookPath(tool)
		if lookErr != nil {
			return nil, fmt.Errorf(
				"%w: %s is not on PATH: %w",
				ErrFixtureUnavailable,
				tool,
				lookErr,
			)
		}
	}

	dir, err := os.MkdirTemp("", "runhold-nocgroup-")
	if err != nil {
		return nil, fmt.Errorf("create the engine's directory: %w", err)
	}

	engine := &Engine{
		DockerHost: "unix://" + filepath.Join(dir, "docker.sock"),
		dir:        dir,
		log:        log,
	}

	err = engine.start()
	if err != nil {
		engine.Stop()

		return nil, err
	}

	err = engine.waitForNone(ctx)
	if err != nil {
		engine.Stop()

		return nil, err
	}

	log.Info("cgroup-driver-none engine ready", slog.String("docker_host", engine.DockerHost))

	return engine, nil
}

// Stop ends the engine and removes its directory. The data root holds files owned by the user's
// subordinate IDs, which only the user namespace can remove, so the removal runs through
// rootlesskit and falls back to a plain removal for whatever that leaves.
func (engine *Engine) Stop() {
	if engine.cmd != nil && engine.cmd.Process != nil {
		_ = engine.cmd.Process.Signal(syscall.SIGTERM)

		done := make(chan struct{})

		go func() {
			_, _ = engine.cmd.Process.Wait()

			close(done)
		}()

		select {
		case <-done:
		case <-time.After(noCgroupStopWait):
			_ = engine.cmd.Process.Kill()

			<-done
		}
	}

	//nolint:gosec,noctx // a fixed command on this fixture's own temp directory, after the engine ended
	rmErr := exec.Command("rootlesskit", "rm", "-rf", engine.dir).Run()
	if rmErr != nil {
		engine.log.Debug("rootlesskit removal failed", slog.String("err", rmErr.Error()))
	}

	_ = os.RemoveAll(engine.dir)
}

func (engine *Engine) start() error {
	logFile, err := os.Create(filepath.Join(engine.dir, "dockerd.log"))
	if err != nil {
		return fmt.Errorf("create the engine's log: %w", err)
	}

	// Not bound to the caller's context: the engine has to outlive the setup call, and Stop is
	// what ends it.
	//nolint:gosec,noctx // the arguments are this function's own constants and a temp directory
	cmd := exec.Command("dockerd-rootless.sh",
		"--data-root", filepath.Join(engine.dir, "data"),
		"--exec-root", filepath.Join(engine.dir, "exec"),
		"--pidfile", filepath.Join(engine.dir, "dockerd.pid"),
		"--host", engine.DockerHost,
		"--exec-opt", "native.cgroupdriver=cgroupfs",
	)
	cmd.Stdout = logFile
	cmd.Stderr = logFile

	err = cmd.Start()
	_ = logFile.Close()

	if err != nil {
		return fmt.Errorf("%w: start dockerd-rootless.sh: %w", ErrFixtureUnavailable, err)
	}

	engine.cmd = cmd

	return nil
}

// waitForNone waits for the engine to answer docker info and requires it to report `none`.
func (engine *Engine) waitForNone(ctx context.Context) error {
	cli, err := dockerclient.New(dockerclient.WithHost(engine.DockerHost))
	if err != nil {
		return fmt.Errorf("create Docker client for %s: %w", engine.DockerHost, err)
	}
	defer cli.Close()

	deadline := time.Now().Add(noCgroupReadyWait)

	ticker := time.NewTicker(dindPollInterval)
	defer ticker.Stop()

	for {
		result, infoErr := cli.Info(ctx, dockerclient.InfoOptions{})
		if infoErr == nil {
			driver := result.Info.CgroupDriver
			if runholddocker.CgroupAccounting(driver) != runholddocker.AccountingCgroupDriverNone {
				return fmt.Errorf("%w: the rootless engine reports cgroup driver %q, not none",
					ErrFixtureUnavailable, driver)
			}

			return nil
		}

		if time.Now().After(deadline) {
			return fmt.Errorf("%w: the rootless engine did not answer within %s: %w; log: %s",
				ErrFixtureUnavailable, noCgroupReadyWait, infoErr, engine.logTail())
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for the rootless engine: %w", ctx.Err())
		case <-ticker.C:
		}
	}
}

func (engine *Engine) logTail() string {
	data, err := os.ReadFile(filepath.Join(engine.dir, "dockerd.log"))
	if err != nil {
		return "(unreadable: " + err.Error() + ")"
	}

	text := strings.TrimSpace(string(data))
	if len(text) > noCgroupLogTail {
		text = text[len(text)-noCgroupLogTail:]
	}

	return text
}

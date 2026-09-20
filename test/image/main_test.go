//go:build image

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

// Package image_test runs the shipped container images and asserts what they actually do when
// started, rather than what their Dockerfiles say.
//
// The text assertions in test/dockerfiles are cheap and catch a deleted line, but they cannot catch
// a misspelled environment variable, a data directory owned by the wrong user, or a base image that
// changed its default user under the build: each of those leaves the Dockerfile reading exactly as
// intended and the image unable to start. These tests start the image the way the deployment
// examples do and read the result.
package image_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// controllerImageTag is the tag these tests build and run. Its own tag rather than the Makefile's,
// so a test run never overwrites an image an operator built to ship.
const controllerImageTag = "runhold-controller:image-test"

const (
	// buildTimeout bounds the image build: a cold cache compiles the controller from scratch.
	buildTimeout = 15 * time.Minute
	// startTimeout is how long a container has to answer its health endpoint.
	startTimeout = 60 * time.Second
	// pollInterval is the gap between attempts while waiting for the controller.
	pollInterval = 250 * time.Millisecond
	// commandTimeout bounds one docker invocation that is not a build.
	commandTimeout = 2 * time.Minute
)

func TestMain(testBinary *testing.M) {
	err := buildControllerImage()
	if err != nil {
		fmt.Fprintf(os.Stderr, "build the controller image: %v\n", err)
		os.Exit(1)
	}

	os.Exit(testBinary.Run())
}

// buildControllerImage builds the shipped controller image from the repository root.
func buildControllerImage() error {
	ctx, cancel := context.WithTimeout(context.Background(), buildTimeout)
	defer cancel()

	// --load is not optional here: with a docker-container builder the result stays in the build
	// cache, and the tests would then run whatever stale image an earlier run left under this tag.
	cmd := exec.CommandContext(ctx, "docker", "buildx", "build",
		"-f", "../../deployments/docker/controller.Dockerfile",
		"-t", controllerImageTag,
		"--load",
		"../..",
	)

	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("docker buildx build: %w\n%s", err, output)
	}

	return nil
}

// docker runs one docker command and returns its trimmed standard output.
func docker(t *testing.T, args ...string) string {
	t.Helper()

	output, err := dockerErr(t, args...)
	if err != nil {
		t.Fatalf("%v\n%s", err, output)
	}

	return output
}

// dockerErr is docker without the fatal: for the callers that expect a command to fail, or that
// clean up after one.
func dockerErr(t *testing.T, args ...string) (string, error) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()

	output, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
	if err != nil {
		return strings.TrimSpace(string(output)),
			fmt.Errorf("docker %s: %w", strings.Join(args, " "), err)
	}

	return strings.TrimSpace(string(output)), nil
}

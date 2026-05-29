//go:build integration

/*
 * This file is part of DriftLock.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * DriftLock is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * DriftLock is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with DriftLock.  If not, see <http://www.gnu.org/licenses/>.
 */

package integration_test

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"testing"
	"time"

	"github.com/leinardi/driftlock/internal/testenv"
)

const clusterUpTimeout = 10 * time.Minute

// cluster is the shared Swarm cluster for all integration tests in this package.
// Initialised once in TestMain; read-only in individual test functions.
var cluster *testenv.Cluster

// provider is kept to call Down in cleanup.
var provider testenv.Provider

func TestMain(m *testing.M) {
	os.Exit(runTests(m))
}

// runTests brings the cluster up, runs all tests, then tears down.
// Returned value is passed to os.Exit by TestMain.
func runTests(testBinary *testing.M) int {
	ctx, cancel := context.WithTimeout(context.Background(), clusterUpTimeout)
	defer cancel()

	// Allow Ctrl-C to trigger cleanup.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		sig, ok := <-sigCh
		if ok {
			fmt.Fprintf(os.Stderr, "\n[testenv] received %s — tearing down cluster\n", sig)
			cancel()
		}
	}()
	defer signal.Stop(sigCh)

	spec, err := testenv.SpecFromEnv()
	if err != nil {
		fmt.Fprintf(os.Stderr, "[testenv] spec from env: %v\n", err)
		return 1
	}

	prov, err := testenv.New()
	if err != nil {
		fmt.Fprintf(os.Stderr, "[testenv] create provider: %v\n", err)
		return 1
	}
	provider = prov

	fmt.Fprintf(os.Stderr, "[testenv] bringing up %s cluster (envid=%s, managers=%d, workers=%d)\n",
		prov.Name(), spec.EnvID, spec.Managers, spec.Workers)

	activeCluster, err := prov.Up(ctx, spec)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[testenv] cluster up: %v\n", err)
		return 1
	}
	cluster = activeCluster

	code := testBinary.Run()

	if !spec.KeepOnFailure || code == 0 {
		fmt.Fprintf(os.Stderr, "[testenv] tearing down cluster (envid=%s)\n", spec.EnvID)
		downErr := prov.Down(context.Background(), cluster)
		if downErr != nil {
			fmt.Fprintf(os.Stderr, "[testenv] cluster down: %v\n", downErr)
		}
	} else {
		fmt.Fprintf(
			os.Stderr,
			"[testenv] DRIFTLOCK_TEST_KEEP_ON_FAILURE=true — cluster kept (envid=%s)\n",
			spec.EnvID,
		)
	}

	return code
}

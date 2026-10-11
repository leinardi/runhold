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

// Package testenv provides integration test infrastructure for spinning up
// real multi-node Docker Swarm clusters. Two providers are available:
//
//   - dind (default): privileged Docker-in-Docker containers on the host daemon.
//     Fast, works on GitHub ubuntu-latest runners, no nested virtualisation.
//   - multipass: real Ubuntu VMs via the multipass CLI. High-fidelity, requires
//     Multipass to be installed on the host (macOS or Linux).
//
// Select the provider with RUNHOLD_TEST_PROVIDER. Cluster topology is
// controlled via RUNHOLD_TEST_MANAGERS and RUNHOLD_TEST_WORKERS.
//
// The package itself is behind the integration build tag, except for the sweep rules, the owner
// label and the log redaction: plain functions with untagged tests, which need no Docker.
package testenv

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// The labels below sit beside LabelEnvID on every resource the DinD provider creates. They are what
// lets a sweep tell an abandoned environment from one a concurrent suite is still using: an age
// alone cannot, because a long run on the same daemon is old too.
const (
	// LabelOwner is "<hostname>:<pid>" of the go test process that created the resource.
	LabelOwner = "runhold.it.owner"
	// LabelStarted is when the environment came up, in RFC 3339.
	LabelStarted = "runhold.it.started"
	// LabelKeep is "true" on the resources of an environment brought up with KeepOnFailure, which
	// a failed run leaves behind on purpose for debugging. The sweep never removes it;
	// make sweep-test-leaks does.
	LabelKeep = "runhold.it.keep"

	// labelTrue is the value a boolean label carries when set.
	labelTrue = "true"
)

var errBadOwner = errors.New("owner is not <hostname>:<pid>")

// Owner is the process that created an environment.
type Owner struct {
	Host string
	PID  int
}

// String formats the owner as the label value.
func (o Owner) String() string {
	return o.Host + ":" + strconv.Itoa(o.PID)
}

// CurrentOwner returns this process on this host.
func CurrentOwner() (Owner, error) {
	host, err := os.Hostname()
	if err != nil {
		return Owner{}, fmt.Errorf("hostname: %w", err)
	}

	return Owner{Host: host, PID: os.Getpid()}, nil
}

// ParseOwner reads an owner label value. The PID is after the last colon, so a hostname may hold
// colons of its own.
func ParseOwner(value string) (Owner, error) {
	colon := strings.LastIndex(value, ":")
	if colon <= 0 {
		return Owner{}, fmt.Errorf("%w: %q", errBadOwner, value)
	}

	pid, err := strconv.Atoi(value[colon+1:])
	if err != nil || pid <= 0 {
		return Owner{}, fmt.Errorf("%w: %q", errBadOwner, value)
	}

	return Owner{Host: value[:colon], PID: pid}, nil
}

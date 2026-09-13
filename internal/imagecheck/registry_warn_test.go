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

package imagecheck

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/logtest"
)

var (
	errListServicesStub   = errors.New("db unavailable")
	errListContainersStub = errors.New("db unavailable (containers)")
)

// listServicesStub is a minimal TrackedImageLister test double: only the ImageRef of each
// returned service/container matters to WarnUnmatchedRegistryHosts.
type listServicesStub struct {
	svcs          []db.Service
	err           error
	containers    []db.Container
	containersErr error
}

func (st *listServicesStub) ListServices(_ context.Context) ([]db.Service, error) {
	return st.svcs, st.err
}

func (st *listServicesStub) ListContainers(_ context.Context) ([]db.Container, error) {
	return st.containers, st.containersErr
}

func TestWarnUnmatchedRegistryHosts_WarnsOnUnmatchedHost(t *testing.T) {
	capture := logtest.Install(t)

	queries := &listServicesStub{svcs: []db.Service{
		{ServiceID: "s1", ImageRef: "nginx:latest"},
	}}

	WarnUnmatchedRegistryHosts(context.Background(), queries, []string{"ghrc.io"})

	found := false

	for _, msg := range capture.Lines() {
		if strings.Contains(msg, "matches no tracked image") {
			found = true
		}
	}

	if !found {
		t.Errorf(
			"expected a warning for unmatched host %q, got messages: %v",
			"ghrc.io",
			capture.Lines(),
		)
	}
}

func TestWarnUnmatchedRegistryHosts_NoWarningWhenMatched(t *testing.T) {
	capture := logtest.Install(t)

	queries := &listServicesStub{svcs: []db.Service{
		{ServiceID: "s1", ImageRef: "ghcr.io/acme/app:latest"},
	}}

	WarnUnmatchedRegistryHosts(context.Background(), queries, []string{"ghcr.io"})

	for _, msg := range capture.Lines() {
		if strings.Contains(msg, "matches no tracked image") {
			t.Errorf("unexpected warning for a matched host: %v", capture.Lines())
		}
	}
}

func TestWarnUnmatchedRegistryHosts_DockerHubAliasMatches(t *testing.T) {
	capture := logtest.Install(t)

	queries := &listServicesStub{svcs: []db.Service{
		{ServiceID: "s1", ImageRef: "nginx:latest"}, // bare ref resolves to docker.io
	}}

	WarnUnmatchedRegistryHosts(context.Background(), queries, []string{"index.docker.io"})

	for _, msg := range capture.Lines() {
		if strings.Contains(msg, "matches no tracked image") {
			t.Errorf(
				"unexpected warning: a Docker Hub alias must match a bare-ref service: %v",
				capture.Lines(),
			)
		}
	}
}

func TestWarnUnmatchedRegistryHosts_NoServicesTrackedYet_WarnsAnyway(t *testing.T) {
	capture := logtest.Install(t)

	queries := &listServicesStub{svcs: nil}

	WarnUnmatchedRegistryHosts(context.Background(), queries, []string{"ghrc.io"})

	found := false

	for _, msg := range capture.Lines() {
		if strings.Contains(msg, "matches no tracked image") {
			found = true
		}
	}

	if !found {
		t.Errorf(
			"expected every configured host to be reported unmatched when nothing is tracked yet, got: %v",
			capture.Lines(),
		)
	}
}

func TestWarnUnmatchedRegistryHosts_DeclaredImageLabelOverridesRegistry(t *testing.T) {
	capture := logtest.Install(t)

	// The raw ImageRef resolves to docker.io (what the Images tab's tracked-image set is keyed
	// on), while a runhold.declared-image label points the actual check target at ghcr.io. Both
	// are genuine matches: neither replaces the other.
	queries := &listServicesStub{svcs: []db.Service{
		{
			ServiceID: "s1",
			ImageRef:  "nginx:latest",
			Labels: sql.NullString{
				Valid:  true,
				String: `{"runhold.declared-image":"ghcr.io/acme/app:latest"}`,
			},
		},
	}}

	WarnUnmatchedRegistryHosts(context.Background(), queries, []string{"ghcr.io", "docker.io"})

	for _, msg := range capture.Lines() {
		if strings.Contains(msg, "matches no tracked image") {
			t.Errorf(
				"both the raw ImageRef registry and the declared-image override target are"+
					" genuine matches and must not warn: %v",
				capture.Lines(),
			)
		}
	}
}

func TestWarnUnmatchedRegistryHosts_DeclaredImageLabelOverride_UnrelatedHostStillWarns(
	t *testing.T,
) {
	capture := logtest.Install(t)

	// Neither the raw ImageRef (docker.io) nor the override target (ghcr.io) is quay.io, so a
	// quay.io host is still genuinely unmatched.
	queries := &listServicesStub{svcs: []db.Service{
		{
			ServiceID: "s1",
			ImageRef:  "nginx:latest",
			Labels: sql.NullString{
				Valid:  true,
				String: `{"runhold.declared-image":"ghcr.io/acme/app:latest"}`,
			},
		},
	}}

	WarnUnmatchedRegistryHosts(context.Background(), queries, []string{"quay.io"})

	found := false

	for _, msg := range capture.Lines() {
		if strings.Contains(msg, "matches no tracked image") {
			found = true
		}
	}

	if !found {
		t.Errorf("expected quay.io to warn as genuinely unmatched, got: %v", capture.Lines())
	}
}

func TestWarnUnmatchedRegistryHosts_DeclaredImageRefSpecOverridesRegistry(t *testing.T) {
	capture := logtest.Install(t)

	// Same override, but via the spec-level DeclaredImageRef rather than a label.
	queries := &listServicesStub{svcs: []db.Service{
		{
			ServiceID:        "s1",
			ImageRef:         "nginx:latest",
			DeclaredImageRef: sql.NullString{Valid: true, String: "ghcr.io/acme/app:latest"},
		},
	}}

	WarnUnmatchedRegistryHosts(context.Background(), queries, []string{"ghcr.io"})

	for _, msg := range capture.Lines() {
		if strings.Contains(msg, "matches no tracked image") {
			t.Errorf(
				"ghcr.io is the DeclaredImageRef override target and must not warn: %v",
				capture.Lines(),
			)
		}
	}
}

func TestWarnUnmatchedRegistryHosts_ContainerOnlyRegistryMatches(t *testing.T) {
	capture := logtest.Install(t)

	// No services at all — the registry is used only by a standalone/Compose container.
	queries := &listServicesStub{containers: []db.Container{
		{ContainerID: "c1", ImageRef: "ghcr.io/acme/app:latest"},
	}}

	WarnUnmatchedRegistryHosts(context.Background(), queries, []string{"ghcr.io"})

	for _, msg := range capture.Lines() {
		if strings.Contains(msg, "matches no tracked image") {
			t.Errorf(
				"ghcr.io is used by a tracked container and must not warn: %v",
				capture.Lines(),
			)
		}
	}
}

func TestWarnUnmatchedRegistryHosts_ListServicesError(t *testing.T) {
	capture := logtest.Install(t)

	queries := &listServicesStub{err: errListServicesStub}

	WarnUnmatchedRegistryHosts(context.Background(), queries, []string{"ghrc.io"})

	found := false

	for _, msg := range capture.Lines() {
		if strings.Contains(msg, "check configured registry hosts against tracked images failed") {
			found = true
		}
	}

	if !found {
		t.Errorf("expected a failure warning when ListServices errors, got: %v", capture.Lines())
	}
}

func TestWarnUnmatchedRegistryHosts_ListContainersError(t *testing.T) {
	capture := logtest.Install(t)

	queries := &listServicesStub{containersErr: errListContainersStub}

	WarnUnmatchedRegistryHosts(context.Background(), queries, []string{"ghrc.io"})

	found := false

	for _, msg := range capture.Lines() {
		if strings.Contains(msg, "check configured registry hosts against tracked images failed") {
			found = true
		}
	}

	if !found {
		t.Errorf(
			"expected a failure warning when ListContainers errors, got: %v",
			capture.Lines(),
		)
	}
}

func TestWarnUnmatchedRegistryHosts_NoHostsConfigured(t *testing.T) {
	capture := logtest.Install(t)

	queries := &listServicesStub{svcs: []db.Service{
		{ServiceID: "s1", ImageRef: "nginx:latest"},
	}}

	WarnUnmatchedRegistryHosts(context.Background(), queries, nil)

	if len(capture.Lines()) != 0 {
		t.Errorf(
			"expected no warnings when no registries are configured, got: %v",
			capture.Lines(),
		)
	}
}

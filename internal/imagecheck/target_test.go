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
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/registry"
)

// A Compose service has an image reference, a declared override, labels and a platform, and no
// Swarm task to infer anything from. These cover the half of the abstraction that a service could
// never exercise: a target that supplies its own platform set.

func TestCheckImage_ComposeTargetIsCheckedOnItsOwnPlatform(t *testing.T) {
	t.Parallel()

	queries := newCheckTestDB(t)

	client := &perPlatformFakeClient{
		byPlatform: map[string]fakeRegistryClient{
			"linux/arm64": {remote: registry.RemoteDigest{Digest: "sha256:arm"}},
		},
		fallback: fakeRegistryClient{remote: registry.RemoteDigest{Digest: "sha256:amd"}},
	}

	eng := New(queries, client, eventbus.New(), labels.UpdateUnspecified)

	target := TargetFromContainer(&db.Container{
		ContainerID:  "ctr-1",
		Name:         "media-web-1",
		ImageRef:     "nginx:latest",
		ImageDigest:  sql.NullString{String: "sha256:running", Valid: true},
		PlatformOS:   sql.NullString{String: "linux", Valid: true},
		PlatformArch: sql.NullString{String: "arm64", Valid: true},
	})

	result, err := eng.CheckImage(context.Background(), &target)
	if err != nil {
		t.Fatalf("CheckImage: %v", err)
	}

	// The container's own platform, not the default one: the node it runs on reported its OS and
	// architecture with it, so checking amd64 here would compare against a manifest the container
	// will never run.
	if result.Platform != "linux/arm64" {
		t.Errorf("platform = %q, want the container's own", result.Platform)
	}

	if result.RemoteDigest != "sha256:arm" {
		t.Errorf("remote digest = %q, want the arm64 manifest's", result.RemoteDigest)
	}

	if result.UpdateState != StateUpdateAvailable {
		t.Errorf(
			"state = %q, want an update against a different running digest",
			result.UpdateState,
		)
	}

	// Persisted under the resolved reference, keyed by platform, exactly as a service's is: the
	// table has no notion of which kind of target wrote a row, and it does not need one.
	rows, err := queries.ListImageChecksForRef(context.Background(), "nginx:latest")
	if err != nil {
		t.Fatalf("list image checks: %v", err)
	}

	if len(rows) != 1 || rows[0].Platform != "linux/arm64" {
		t.Errorf("rows = %+v, want one row for the container's platform", rows)
	}
}

func TestCheckImage_ComposeTargetWithNoPlatformFallsBackWithoutClaimingAuthority(t *testing.T) {
	t.Parallel()

	queries := newCheckTestDB(t)
	client := &fakeRegistryClient{remote: registry.RemoteDigest{Digest: "sha256:new"}}
	eng := New(queries, client, eventbus.New(), labels.UpdateUnspecified)

	// An agent that has not reported the container's platform yet: the check still runs, against
	// the default platform, but the set is a guess and must not be treated as the whole truth.
	target := TargetFromContainer(&db.Container{
		ContainerID: "ctr-2",
		Name:        "media-api-1",
		ImageRef:    "nginx:latest",
	})

	if len(target.Platforms) != 0 || target.PlatformsComplete {
		t.Fatalf("target = %+v, want no platform set and no claim of completeness", target)
	}

	result, err := eng.CheckImage(context.Background(), &target)
	if err != nil {
		t.Fatalf("CheckImage: %v", err)
	}

	if result.Platform != defaultPlatformOS+"/"+defaultPlatformArch {
		t.Errorf("platform = %q, want the default fallback", result.Platform)
	}
}

// TestReconciliation_UnionsComposeTargetsSoNeitherKindDeletesTheOther is the invariant that keeps
// the shared image_checks table safe once two kinds of target write to it. Reconciliation deletes
// rows for a resolved reference whose platform is outside the union of everything that resolves to
// it — so if that union were computed from services alone, every service sweep would delete the
// rows a Compose container wrote, and a Compose workload's status would disappear and reappear on
// alternate sweeps.
func TestReconciliation_UnionsComposeTargetsSoNeitherKindDeletesTheOther(t *testing.T) {
	t.Parallel()

	queries := newCheckTestDB(t)
	ctx := context.Background()

	insertComposeContainer(t, queries, "ctr-amd64", "nginx:latest", "linux", "amd64")

	eng := New(queries, &fakeRegistryClient{}, eventbus.New(), labels.UpdateUnspecified)

	shared, complete := eng.sharedResolvedRefPlatforms(ctx, "", "nginx:latest")
	if !complete {
		t.Fatal("the union was reported incomplete with every platform known")
	}

	if _, ok := shared["linux/amd64"]; !ok {
		t.Errorf("union = %v, want the Compose container's platform in it", shared)
	}
}

func TestReconciliation_AComposeTargetWithNoPlatformMakesTheUnionUntrustworthy(t *testing.T) {
	t.Parallel()

	queries := newCheckTestDB(t)
	ctx := context.Background()

	// An agent that has not reported the container's platform: the row it wrote is under the
	// default platform and cannot be told apart from one nothing owns any more, so nothing may be
	// deleted for this reference at all.
	insertComposeContainer(t, queries, "ctr-unknown", "nginx:latest", "", "")

	eng := New(queries, &fakeRegistryClient{}, eventbus.New(), labels.UpdateUnspecified)

	_, complete := eng.sharedResolvedRefPlatforms(ctx, "", "nginx:latest")
	if complete {
		t.Error("a union built over a container of unknown platform was reported complete")
	}
}

func TestCheckImage_AComposeTargetLeavesASiblingsRowAlone(t *testing.T) {
	t.Parallel()

	queries := newCheckTestDB(t)
	ctx := context.Background()

	// One project, two architectures — the shape a mixed-architecture fleet produces. Checking the
	// arm64 one must not decide the amd64 row is obsolete.
	insertComposeContainer(t, queries, "ctr-amd64", "nginx:latest", "linux", "amd64")
	insertComposeContainer(t, queries, "ctr-arm64", "nginx:latest", "linux", "arm64")

	err := queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:    "nginx:latest",
		Platform:    "linux/amd64",
		LastCheckAt: 1,
	})
	if err != nil {
		t.Fatalf("seed image check: %v", err)
	}

	client := &fakeRegistryClient{remote: registry.RemoteDigest{Digest: "sha256:new"}}
	eng := New(queries, client, eventbus.New(), labels.UpdateUnspecified)

	target := TargetFromContainer(&db.Container{
		ContainerID:    "ctr-arm64",
		Name:           "media-web-2",
		ImageRef:       "nginx:latest",
		ComposeProject: sql.NullString{String: "media", Valid: true},
		ComposeService: sql.NullString{String: "web", Valid: true},
		PlatformOS:     sql.NullString{String: "linux", Valid: true},
		PlatformArch:   sql.NullString{String: "arm64", Valid: true},
	})

	_, err = eng.CheckImage(ctx, &target)
	if err != nil {
		t.Fatalf("CheckImage: %v", err)
	}

	rows, err := queries.ListImageChecksForRef(ctx, "nginx:latest")
	if err != nil {
		t.Fatalf("list image checks: %v", err)
	}

	if len(rows) != 2 {
		t.Fatalf("rows = %+v, want both platforms kept", rows)
	}
}

// insertComposeContainer records a container the way a Compose project's would be collected.
//
//nolint:unparam // fixture kept general on purpose: a container declares its own image
func insertComposeContainer(
	t *testing.T,
	queries *db.Queries,
	containerID, imageRef, platformOS, platformArch string,
) {
	t.Helper()

	params := &db.UpsertContainerParams{
		ContainerID: containerID,
		// No agent: these fixtures are about what the engine does with a container row, and an
		// agent_id would only add a foreign key to satisfy.
		Name:           containerID,
		ImageRef:       imageRef,
		Status:         "running",
		ComposeProject: sql.NullString{String: "media", Valid: true},
		ComposeService: sql.NullString{String: "web", Valid: true},
		CollectedAt:    time.Now().UTC().Format(time.RFC3339),
	}

	if platformOS != "" {
		params.PlatformOS = sql.NullString{String: platformOS, Valid: true}
		params.PlatformArch = sql.NullString{String: platformArch, Valid: true}
	}

	err := queries.UpsertContainer(context.Background(), params)
	if err != nil {
		t.Fatalf("upsert container %q: %v", containerID, err)
	}
}

func TestDetermineResolveRefForTarget_KeepsTheServicePrecedence(t *testing.T) {
	t.Parallel()

	const (
		running  = "nginx:latest"
		declared = "nginx:1.28"
		labeled  = "nginx:1.29"
	)

	cases := []struct {
		name   string
		target CheckTarget
		policy labels.Policy
		want   string
	}{
		{
			name:   "nothing overrides what the target runs",
			target: CheckTarget{ImageRef: running},
			want:   running,
		},
		{
			name:   "a spec-level declared reference outranks it",
			target: CheckTarget{ImageRef: running, DeclaredRef: declared},
			want:   declared,
		},
		{
			// The label is the operator's most specific statement, so it wins even over a declared
			// reference — the same order a Swarm service has always used.
			name:   "the label outranks both",
			target: CheckTarget{ImageRef: running, DeclaredRef: declared},
			policy: labels.Policy{DeclaredImage: labeled},
			want:   labeled,
		},
		{
			name:   "an unparseable label falls back rather than failing",
			target: CheckTarget{ImageRef: running},
			policy: labels.Policy{DeclaredImage: "::not a ref::"},
			want:   running,
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			defaultRef := mustParseRef(t, testCase.target.ImageRef)

			_, resolved := DetermineResolveRefForTarget(
				&testCase.target, &testCase.policy, defaultRef)
			if resolved != testCase.want {
				t.Errorf("resolved = %q, want %q", resolved, testCase.want)
			}
		})
	}
}

func mustParseRef(t *testing.T, ref string) image.Ref {
	t.Helper()

	parsed, err := image.Parse(ref)
	if err != nil {
		t.Fatalf("parse %q: %v", ref, err)
	}

	return parsed
}

// TestContainerTargets_CollapsesReplicasOfOneImage: image_checks is keyed by (reference, platform), so
// six replicas of one image are one question. Keying on anything a container carries per instance --
// Compose stamps a container number and a config hash on every one -- would dedupe nothing, and the
// registry client caches successes but not failures, so a refusing registry would be asked once per
// container on every sweep.
func TestContainerTargets_CollapsesReplicasOfOneImage(t *testing.T) {
	t.Parallel()

	queries := newCheckTestDB(t)
	ctx := context.Background()

	for _, name := range []string{"media-web-1", "media-web-2", "media-web-3"} {
		insertComposeContainerWithLabels(
			t,
			queries,
			name,
			"nginx:latest",
			"linux",
			"amd64",
			`{"com.docker.compose.project":"media","com.docker.compose.container-number":"`+name+`",`+
				`"com.docker.compose.config-hash":"`+name+`-hash"}`,
		)
	}

	eng := New(queries, &fakeRegistryClient{}, eventbus.New(), labels.UpdateUnspecified)

	targets := eng.containerTargets(ctx)
	if len(targets) != 1 {
		t.Fatalf("built %d targets for one image on one platform, want 1", len(targets))
	}
}

func TestContainerTargets_KeepsTargetsThatAskDifferentQuestions(t *testing.T) {
	t.Parallel()

	queries := newCheckTestDB(t)
	ctx := context.Background()

	insertComposeContainer(t, queries, "amd", "nginx:latest", "linux", "amd64")
	insertComposeContainer(t, queries, "arm", "nginx:latest", "linux", "arm64")
	insertComposeContainerWithLabels(t, queries, "declared", "nginx:latest", "linux", "amd64",
		`{"com.docker.compose.project":"media","runhold.declared-image":"nginx:mainline"}`)

	eng := New(queries, &fakeRegistryClient{}, eventbus.New(), labels.UpdateUnspecified)

	// Two platforms are two rows, and a declared-image override resolves somewhere else entirely --
	// three questions, however similar the containers look.
	targets := eng.containerTargets(ctx)
	if len(targets) != 3 {
		t.Errorf("built %d targets, want one per distinct question", len(targets))
	}
}

func TestContainerTargets_AnswersForStandaloneContainersToo(t *testing.T) {
	t.Parallel()

	queries := newCheckTestDB(t)
	ctx := context.Background()

	// No Compose labels at all: a container someone started by hand. It still declares a reference,
	// and a floating tag on it can fall behind the registry exactly as a service's can — which is
	// what plan 4.2 deferred to this phase rather than to nothing.
	err := queries.UpsertContainer(ctx, &db.UpsertContainerParams{
		ContainerID: "solo",
		Name:        "solo",
		ImageRef:    "nginx:latest",
		Status:      "running",
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("upsert container: %v", err)
	}

	eng := New(queries, &fakeRegistryClient{}, eventbus.New(), labels.UpdateUnspecified)

	targets := eng.containerTargets(ctx)
	if len(targets) != 1 || targets[0].ID != "solo" {
		t.Errorf("targets = %+v, want the standalone container", targets)
	}
}

func TestContainerTargets_SkipsAContainerRunningAnImageNobodyCanName(t *testing.T) {
	t.Parallel()

	queries := newCheckTestDB(t)
	ctx := context.Background()

	// Docker reports the image ID in a container's summary once its image no longer resolves to a
	// repository tag — the ordinary state after a rebuild. That string parses as
	// `docker.io/library/sha256:<hex>`, so checking it would ask Hub about a repository that does
	// not exist and then show the 404 as a registry failure on a healthy container.
	const imageID = "sha256:0e901e68141fd02f237cf63eb842529f8a9500636a9b5efa9b5b6a02b9ee1e14"

	cases := map[string]db.UpsertContainerParams{
		"the reference is a full image ID": {
			ContainerID: "by-id",
			Name:        "by-id",
			ImageRef:    imageID,
		},
		"the reference is a short image ID": {
			ContainerID: "by-short-id",
			Name:        "by-short-id",
			ImageRef:    "0e901e68141f",
		},
		"the reference repeats the container's own image id": {
			ContainerID: "matching",
			Name:        "matching",
			ImageRef:    imageID,
			ImageID:     sql.NullString{String: imageID, Valid: true},
		},
	}

	for name, params := range cases {
		params.Status = "running"
		params.CollectedAt = time.Now().UTC().Format(time.RFC3339)

		err := queries.UpsertContainer(ctx, &params)
		if err != nil {
			t.Fatalf("upsert container for %q: %v", name, err)
		}
	}

	eng := New(queries, &fakeRegistryClient{}, eventbus.New(), labels.UpdateUnspecified)

	if targets := eng.containerTargets(ctx); len(targets) != 0 {
		t.Errorf(
			"targets = %+v, want none: none of these names an image anyone could pull",
			targets,
		)
	}
}

func TestContainerTargets_SkipsWhatTheServicePathAlreadyAnswers(t *testing.T) {
	t.Parallel()

	queries := newCheckTestDB(t)
	ctx := context.Background()

	// A one-off `docker compose run` container is not part of what anybody deployed, and a
	// Swarm-task container is answered by its service -- checking it here would count it twice.
	insertComposeContainerWithLabels(t, queries, "oneoff", "nginx:latest", "linux", "amd64",
		`{"com.docker.compose.project":"media","com.docker.compose.oneoff":"True"}`)

	err := queries.UpsertContainer(ctx, &db.UpsertContainerParams{
		ContainerID:    "swarm-task",
		Name:           "swarm-task",
		ImageRef:       "nginx:latest",
		Status:         "running",
		ComposeProject: sql.NullString{String: "media", Valid: true},
		ComposeService: sql.NullString{String: "web", Valid: true},
		SwarmTaskID:    sql.NullString{String: "task-1", Valid: true},
		CollectedAt:    time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("upsert container: %v", err)
	}

	eng := New(queries, &fakeRegistryClient{}, eventbus.New(), labels.UpdateUnspecified)

	if targets := eng.containerTargets(ctx); len(targets) != 0 {
		t.Errorf("targets = %+v, want none", targets)
	}
}

// insertComposeContainerWithLabels is insertComposeContainer with the label set spelled out, for
// the cases that turn on what the labels say.
func insertComposeContainerWithLabels(
	t *testing.T,
	queries *db.Queries,
	containerID, imageRef, platformOS, platformArch, labelsJSON string,
) {
	t.Helper()

	err := queries.UpsertContainer(context.Background(), &db.UpsertContainerParams{
		ContainerID:    containerID,
		Name:           containerID,
		ImageRef:       imageRef,
		Status:         "running",
		Labels:         sql.NullString{String: labelsJSON, Valid: labelsJSON != ""},
		ComposeProject: sql.NullString{String: "media", Valid: true},
		ComposeService: sql.NullString{String: "web", Valid: true},
		PlatformOS:     sql.NullString{String: platformOS, Valid: platformOS != ""},
		PlatformArch:   sql.NullString{String: platformArch, Valid: platformArch != ""},
		CollectedAt:    time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("upsert container %q: %v", containerID, err)
	}
}

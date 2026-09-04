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
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	gcrreg "github.com/google/go-containerregistry/pkg/registry"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/registry"
	"github.com/leinardi/runhold/internal/server"
)

// releaseTags is what the repository publishes: a running version, a newer patch, a newer minor, a
// newer major, a prerelease a stable running tag must ignore, and a floating tag that is not a
// version at all.
var releaseTags = []string{"1.2.3", "1.2.4", "1.3.0", "2.0.0", "1.2.5-rc1", "latest"}

// TestE2E_V0_7_Release drives release detection end to end against a real registry: a real
// repository with real tags, listed over HTTP by the controller's own registry client, projected
// onto the API a browser reads.
//
// It exists because every layer below it is tested with a fake tag lister. The one thing those
// cannot prove is that the request Runhold actually sends is one a registry answers, and that what
// comes back survives the whole path to the field an operator looks at.
func TestE2E_V0_7_Release(t *testing.T) {
	requireCluster(t)

	regSrv := httptest.NewServer(gcrreg.New())
	t.Cleanup(regSrv.Close)

	regAddr := strings.TrimPrefix(regSrv.URL, "http://")

	for _, tag := range releaseTags {
		pushTestImage(t, regAddr+"/test/app:"+tag, "content="+tag+"\n")
	}

	runningRef := regAddr + "/test/app:1.2.3"

	fix := newController(t, testBootstrapToken)
	svcID := deploySwarmService(t, cluster, runningRef, "v07-release")

	agentID, rawToken := fix.enroll(t, testBootstrapToken, cluster.Manager.Name)
	launchAgent(t, fix.baseURL, agentID, rawToken, cluster.Manager.DockerHost)

	ready := poll(t, inventoryWait, func() bool {
		var result struct {
			Items []struct {
				ServiceID string `json:"serviceId"`
			} `json:"items"`
		}

		fix.get(t, "/api/services", &result)

		for _, item := range result.Items {
			if item.ServiceID == svcID {
				return true
			}
		}

		return false
	})
	require.True(t, ready, "the service must appear in inventory within %s", inventoryWait)

	t.Run("full_sweep_detects_the_newer_major", func(subT *testing.T) {
		var summary struct {
			Releases struct {
				Checked        int `json:"checked"`
				MajorAvailable int `json:"majorAvailable"`
			} `json:"releases"`
		}

		fix.mustPost(subT, "/api/images/check", nil, http.StatusOK, &summary)

		assert.Positive(subT, summary.Releases.Checked, "the sweep checked no references")
		assert.Equal(subT, 1, summary.Releases.MajorAvailable)

		// The persisted row: detection state written, delivery watermark untouched. The two
		// halves have different owners, and this is where that separation becomes observable.
		row, err := fix.queries.GetImageReleaseCheck(subT.Context(), runningRef)
		require.NoError(subT, err, "release detection persisted no row for %s", runningRef)
		assert.Equal(subT, "major-available", row.Status)
		assert.Equal(subT, "2.0.0", row.LatestMajor.String)
		assert.Equal(subT, "1.3.0", row.LatestMinor.String)
		assert.Equal(subT, "1.2.4", row.LatestPatch.String)
		assert.False(subT, row.NotifiedMajor.Valid, "detection advanced the delivery watermark")

		// 1.2.5-rc1 is a prerelease and the running tag is stable, so it is not a candidate: an
		// operator on a released version has not asked to be told about release candidates.
		assert.NotContains(subT, row.CandidatesJSON, "rc1")

		// latest is not a version, so it never appears as something newer than 1.2.3.
		assert.NotContains(subT, row.CandidatesJSON, "latest")

		var services struct {
			Items []struct {
				ServiceID   string  `json:"serviceId"`
				UpdateState *string `json:"updateState"`
				Release     *struct {
					Status       string `json:"status"`
					RunningTag   string `json:"runningTag"`
					LatestPatch  string `json:"latestPatch"`
					LatestMajor  string `json:"latestMajor"`
					PolicySource string `json:"policySource"`
				} `json:"release"`
			} `json:"items"`
		}

		fix.get(subT, "/api/services", &services)

		var found bool

		for _, item := range services.Items {
			if item.ServiceID != svcID {
				continue
			}

			found = true

			require.NotNil(subT, item.Release, "the service carries no release object")
			assert.Equal(subT, "major-available", item.Release.Status)
			assert.Equal(subT, "1.2.3", item.Release.RunningTag)
			assert.Equal(subT, "1.2.4", item.Release.LatestPatch)
			assert.Equal(subT, "2.0.0", item.Release.LatestMajor)
			assert.Equal(subT, "default", item.Release.PolicySource)

			// The update state is raised too: the service is current on its own reference, and a
			// newer major is the one thing worth saying about it — informationally.
			require.NotNil(subT, item.UpdateState)
			assert.Equal(subT, "major-available", *item.UpdateState)
		}

		require.True(subT, found, "service %s missing from /api/services", svcID)
	})

	// Scenario (b) of D6: with no route configured, nothing is delivered, so the watermark never
	// moves and the detection is published again on the next pass. The emitter's contract is that
	// publishing proves only that the bus accepted the event — a release that reached nobody stays
	// outstanding rather than being recorded as sent.
	//
	// Scenario (a) — a configured webhook route, exactly one delivery, the watermark advancing and
	// suppressing the second scan — needs the notifier half, which lands with the release notifier
	// in 3.2. It is that phase's test to add here.
	t.Run("undelivered_detection_is_re_emitted_and_never_marked", func(subT *testing.T) {
		wsCtx, cancel := context.WithTimeout(subT.Context(), 20*time.Second)
		defer cancel()

		wsURL := "ws" + strings.TrimPrefix(fix.baseURL, "http") + "/api/stream/events"

		//nolint:bodyclose // body is hijacked by the WebSocket library after upgrade
		conn, _, dialErr := websocket.Dial(wsCtx, wsURL, nil)
		require.NoError(subT, dialErr, "dial the browser event stream")

		defer conn.CloseNow()

		// Re-posted inside the wait rather than once before it: the stream handler subscribes to
		// the bus after the WebSocket upgrade completes, so a publish that lands in that window
		// reaches no subscriber. Sweeping again costs a cached tag list and nothing more.
		assert.True(
			subT,
			awaitReleaseDetected(subT, wsCtx, conn, runningRef, func() {
				fix.mustPost(subT, "/api/images/check", nil, http.StatusOK, nil)
			}),
			"the detection must be published again while nothing has delivered it",
		)

		row, err := fix.queries.GetImageReleaseCheck(subT.Context(), runningRef)
		require.NoError(subT, err)
		assert.False(subT, row.NotifiedMajor.Valid,
			"the watermark moved without anything delivering the notification")

		// The notification a release would produce is scoped to the image, so that is where a
		// dispatch record would be. There is none: nothing was routed, so nothing was sent.
		dispatches, err := fix.queries.ListNotificationDispatchesByTarget(
			subT.Context(),
			"image",
			runningRef,
			10,
		)
		require.NoError(subT, err)
		assert.Empty(subT, dispatches, "no route is configured, so nothing may be dispatched")
	})
}

// awaitReleaseDetected sweeps until a release.detected event naming ref arrives, or the context
// expires.
//
// It sweeps repeatedly because the stream handler subscribes to the bus only after the WebSocket
// upgrade completes, so a publish that lands in that window reaches no subscriber. Repeating costs
// a cached tag list and nothing more.
//
// The sweeps run on the test goroutine and the reads run beside it: a helper goroutine that
// asserted, or that outlived the test while holding its context, would turn a timing window into a
// panic in the test binary rather than a failed assertion.
func awaitReleaseDetected(
	t *testing.T,
	ctx context.Context,
	conn *websocket.Conn,
	ref string,
	sweep func(),
) bool {
	t.Helper()

	detected := make(chan string, 16)

	go func() {
		defer close(detected)

		for {
			var msg struct {
				Type    string `json:"type"`
				Payload []struct {
					ImageRef string `json:"imageRef"`
					Kind     string `json:"kind"`
				} `json:"payload"`
			}

			readErr := wsjson.Read(ctx, conn, &msg)
			if readErr != nil {
				return
			}

			if msg.Type != "release.detected" {
				continue
			}

			for _, entry := range msg.Payload {
				// Dropped rather than blocked on a full buffer: this goroutine must never
				// outlive the read loop waiting for a reader that has gone home.
				select {
				case detected <- entry.ImageRef:
				default:
				}
			}
		}
	}()

	for {
		sweep()

		select {
		case got, open := <-detected:
			if !open {
				return false
			}

			if got == ref {
				return true
			}
		case <-time.After(250 * time.Millisecond):
		case <-ctx.Done():
			return false
		}
	}
}

// TestE2E_V0_7_ReleasePrivateRegistry proves the credential path applies to tag listing, not only
// to digest resolution: an authenticated repository is listed when a credential is configured for
// its host, and reports check-failed when none is.
//
// The registry is in-process rather than the containerized registry:2 the v0.6 credential cases
// use. Those cases measure the *node's* pull, and their registry is published on the node's own
// loopback inside DinD — an address the controller, which runs in this test process, cannot reach
// at all. Tag listing is controller-side work, so the registry has to be somewhere the controller
// can actually talk to for the measurement to mean anything.
func TestE2E_V0_7_ReleasePrivateRegistry(t *testing.T) {
	requireCluster(t)

	const (
		user     = "runhold-release"
		password = "correct-horse-battery-staple"
	)

	// One registry, two front doors: pushes go in unauthenticated, and everything the controller
	// does goes through the door that demands a credential. Storage is keyed by repository path,
	// so both see the same repository.
	reg := gcrreg.New()

	pushSrv := httptest.NewServer(reg)
	t.Cleanup(pushSrv.Close)

	authSrv := httptest.NewServer(basicAuthRegistry(reg, user, password))
	t.Cleanup(authSrv.Close)

	pushAddr := strings.TrimPrefix(pushSrv.URL, "http://")
	authAddr := strings.TrimPrefix(authSrv.URL, "http://")

	for _, tag := range []string{"1.2.3", "2.0.0"} {
		pushTestImage(t, pushAddr+"/test/private:"+tag, "content="+tag+"\n")
	}

	runningRef := authAddr + "/test/private:1.2.3"

	t.Setenv("RUNHOLD_TEST_REGISTRY_USER", user)
	t.Setenv("RUNHOLD_TEST_REGISTRY_PASSWORD", password)

	t.Run("with_a_credential_the_tags_are_listed", func(subT *testing.T) {
		fix := newControllerWithRegistries(subT, []config.RegistryConfig{{
			Host: authAddr,
			Auth: config.RegistryAuthConfig{
				Type:        "env",
				UsernameEnv: "RUNHOLD_TEST_REGISTRY_USER",
				PasswordEnv: "RUNHOLD_TEST_REGISTRY_PASSWORD",
			},
		}})

		seedReleaseService(subT, fix, "svc-private", runningRef)

		fix.mustPost(subT, "/api/images/check", nil, http.StatusOK, nil)

		row, err := fix.queries.GetImageReleaseCheck(subT.Context(), runningRef)
		require.NoError(subT, err, "release detection persisted no row")
		assert.Equal(subT, "major-available", row.Status)
		assert.Equal(subT, "2.0.0", row.LatestMajor.String)
	})

	t.Run("without_one_the_listing_fails_rather_than_reporting_none", func(subT *testing.T) {
		fix := newControllerWithRegistries(subT, nil)

		seedReleaseService(subT, fix, "svc-private", runningRef)

		fix.mustPost(subT, "/api/images/check", nil, http.StatusOK, nil)

		row, err := fix.queries.GetImageReleaseCheck(subT.Context(), runningRef)
		require.NoError(subT, err, "release detection persisted no row")

		// check-failed, not none: Runhold could not find out, which is a different claim from
		// "this repository publishes nothing newer".
		assert.Equal(subT, "check-failed", row.Status)
		assert.Equal(subT, "no_credential", row.FailureClass.String)
	})
}

// basicAuthRegistry gates a registry behind HTTP Basic, the scheme go-containerregistry falls back
// to when a registry challenges without a token endpoint.
func basicAuthRegistry(next http.Handler, user, password string) http.Handler {
	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		gotUser, gotPassword, ok := req.BasicAuth()
		if !ok || gotUser != user || gotPassword != password {
			resp.Header().Set("WWW-Authenticate", `Basic realm="runhold"`)
			resp.WriteHeader(http.StatusUnauthorized)

			return
		}

		next.ServeHTTP(resp, req)
	})
}

// seedReleaseService writes the service row directly: what this case measures is controller-side
// tag listing, and routing it through a real deployment would add an agent, a Swarm rollout and a
// pull that cannot succeed anyway, none of which the credential path depends on.
func seedReleaseService(t *testing.T, fix *ctrlFixture, serviceID, imageRef string) {
	t.Helper()

	err := fix.queries.UpsertService(t.Context(), &db.UpsertServiceParams{
		ServiceID:   serviceID,
		Name:        serviceID,
		Mode:        "replicated",
		ImageRef:    imageRef,
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
	})
	require.NoError(t, err, "seed the service row")
}

// newControllerWithRegistries is newController with configured registry credentials, which is what
// a credential-facing case needs and no other fixture provides.
func newControllerWithRegistries(
	t *testing.T,
	registries []config.RegistryConfig,
) *ctrlFixture {
	t.Helper()

	sqlDB, err := db.Open(t.Context(), ":memory:")
	require.NoError(t, err, "open in-memory DB")
	t.Cleanup(func() { _ = sqlDB.Close() })

	err = db.Migrate(t.Context(), sqlDB)
	require.NoError(t, err, "migrate DB")

	queries := db.New(sqlDB)

	credStore, err := registry.NewCredentialStore(registries)
	require.NoError(t, err, "build the credential store")

	hosts := make([]string, 0, len(registries))
	for _, reg := range registries {
		hosts = append(hosts, reg.Host)
	}

	srv := server.New(
		config.ServerConfig{},
		config.AuthConfig{BootstrapToken: testBootstrapToken},
		config.ImageConfig{},
		config.TerminalConfig{},
		config.MaintenanceConfig{},
		config.InventoryConfig{CompletenessStaleAfter: time.Minute},
		config.ResourcesConfig{ReclaimCandidateAfter: time.Hour},
		config.NotificationsConfig{},
		config.MetricsConfig{},
		config.AgentsConfig{},
		config.TelemetryConfig{},
		hosts,
		audit.New(queries),
		queries,
		registry.New(credStore, 0),
	)

	testSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(testSrv.Close)

	return &ctrlFixture{
		baseURL: testSrv.URL,
		queries: queries,
		client:  testSrv.Client(),
	}
}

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
	"archive/tar"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	gcrreg "github.com/google/go-containerregistry/pkg/registry"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/tarball"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/registry"
	rawdocker "github.com/moby/moby/client"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/leinardi/runhold/internal/testenv"
)

// quietRegistry is the in-process registry the digest and release cases serve images from, with
// its request log discarded. It logs every GET /v2/... it answers to stderr otherwise, which is
// several hundred lines per suite run and buries the output that a failing case actually needs.
func quietRegistry() http.Handler {
	return gcrreg.New(gcrreg.Logger(log.New(io.Discard, "", 0)))
}

// registryImage serves the private registry these cases push to and pull from.
//
// Reached at 127.0.0.1 from the node's own daemon: Docker treats loopback registries as insecure by
// default, so this needs no daemon configuration — which is what keeps the measurement about
// credentials rather than about TLS provisioning.
const registryImage = "registry:2"

const (
	registryUser     = "runhold"
	registryPassword = "correct-horse-battery-staple"
	registryPort     = "5000"
	registryHost     = "127.0.0.1:" + registryPort
)

// registryWait bounds one registry-facing Docker API call, including the push.
const registryWait = 120 * time.Second

// pushTestImage creates a minimal OCI image with the given content as a single tar
// layer, pushes it to imageRef, and returns the manifest digest ("sha256:...").
// Calling it twice with different content under the same tag produces two distinct digests.
func pushTestImage(t *testing.T, imageRef, content string) string {
	t.Helper()

	var buf bytes.Buffer

	tw := tar.NewWriter(&buf)
	data := []byte(content)
	err := tw.WriteHeader(&tar.Header{Name: "content.txt", Size: int64(len(data)), Mode: 0o644})
	require.NoError(t, err)
	_, err = tw.Write(data)
	require.NoError(t, err)
	err = tw.Close()
	require.NoError(t, err)

	// LayerFromOpener, not the deprecated LayerFromReader: the latter spools the reader into a
	// temp file it never removes, and the buffer is already in memory.
	layer, err := tarball.LayerFromOpener(func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(buf.Bytes())), nil
	})
	require.NoError(t, err)

	img, err := mutate.AppendLayers(empty.Image, layer)
	require.NoError(t, err)

	ref, err := name.ParseReference(imageRef, name.Insecure)
	require.NoError(t, err)

	err = remote.Write(ref, img, remote.WithAuth(authn.Anonymous))
	require.NoError(t, err)

	digest, err := img.Digest()
	require.NoError(t, err)

	return digest.String()
}

// deploySwarmService creates a single-replica Swarm service inside the test cluster
// with the given image reference. Does not wait for tasks to start — services pointing
// at the in-process registry will fail to pull from within DinD, which is expected.
// Returns the Docker service ID.
func deploySwarmService(t *testing.T, cl *testenv.Cluster, imageRef, baseName string) string {
	t.Helper()

	return deployService(t, cl, baseName, imageRef, deployOpts{bare: true})
}

// privateImage stands up an authenticated registry, pushes an image into it, and returns the
// reference — with the local copy removed, so a later pull has to reach the registry and therefore
// has to authenticate.
func privateImage(t *testing.T, cli *rawdocker.Client) string {
	t.Helper()

	startPrivateRegistry(t, cli)

	pullTestImage(t, cli, composeAppImage)

	reference := registryHost + "/" + testenv.ResourceName(cluster.Spec.EnvID, "private") + ":1"

	ctx, cancel := opCtx()
	defer cancel()

	err := tagImage(ctx, cli, composeAppImage, reference)
	require.NoError(t, err, "tag the image for the private registry")

	pushPrivateImage(t, cli, reference)

	// Removed locally on purpose: with the image present the daemon could satisfy `--pull always`
	// from cache in some paths, and the case would prove nothing about credentials. Not registered
	// as cleanup — the cluster itself is torn down, and a removal running after the test's context
	// is canceled only logs a cancellation.
	removeImageIfPresent(t, cli, reference)

	return reference
}

// startPrivateRegistry runs registry:2 with htpasswd authentication, published on the node's
// loopback so the daemon reaches it without any insecure-registry configuration.
func startPrivateRegistry(t *testing.T, cli *rawdocker.Client) {
	t.Helper()

	pullTestImage(t, cli, registryImage)

	ctx, cancel := opCtx()
	defer cancel()

	created, err := cli.ContainerCreate(ctx, rawdocker.ContainerCreateOptions{
		Config: &container.Config{
			Image: registryImage,
			Env: []string{
				"REGISTRY_AUTH=htpasswd",
				"REGISTRY_AUTH_HTPASSWD_REALM=Runhold Test Registry",
				"REGISTRY_AUTH_HTPASSWD_PATH=/auth/htpasswd",
			},
			Labels: map[string]string{testenv.LabelEnvID: cluster.Spec.EnvID},
		},
		HostConfig: &container.HostConfig{
			PortBindings: network.PortMap{
				network.MustParsePort(registryPort + "/tcp"): []network.PortBinding{
					{HostIP: netip.AddrFrom4([4]byte{127, 0, 0, 1}), HostPort: registryPort},
				},
			},
		},
		Name: testenv.ResourceName(cluster.Spec.EnvID, "registry"),
	})
	require.NoError(t, err, "create the private registry")

	t.Cleanup(func() {
		removeCtx, cancelRemove := opCtx()
		defer cancelRemove()

		_, _ = cli.ContainerRemove(
			removeCtx,
			created.ID,
			rawdocker.ContainerRemoveOptions{Force: true},
		)
	})

	copyInto(t, cli, created.ID, map[string]string{"auth/htpasswd": htpasswdLine(t)})

	_, err = cli.ContainerStart(ctx, created.ID, rawdocker.ContainerStartOptions{})
	require.NoError(t, err, "start the private registry")
}

// htpasswdLine is the registry's user database: one bcrypt-hashed account, which is the only
// format registry:2 accepts.
func htpasswdLine(t *testing.T) string {
	t.Helper()

	hashed, err := bcrypt.GenerateFromPassword([]byte(registryPassword), bcrypt.DefaultCost)
	require.NoError(t, err, "hash the registry password")

	return registryUser + ":" + string(hashed) + "\n"
}

// pushPrivateImage pushes with credentials, retrying while the registry finishes starting.
func pushPrivateImage(t *testing.T, cli *rawdocker.Client, reference string) {
	t.Helper()

	//nolint:gosec // G117: Password is a field of the Docker SDK type the push API requires, and
	// the value is this test registry's own throwaway password.
	auth, err := json.Marshal(registry.AuthConfig{
		Username:      registryUser,
		Password:      registryPassword,
		ServerAddress: registryHost,
	})
	require.NoError(t, err, "encode the push credentials")

	encoded := base64.URLEncoding.EncodeToString(auth)

	// The registry is a container that has just been started; a first push can land before it is
	// listening. Retried rather than slept on, so a slow node costs time and not a failure.
	require.Eventuallyf(t, func() bool {
		ctx, cancel := opCtx()
		defer cancel()

		body, pushErr := cli.ImagePush(
			ctx,
			reference,
			rawdocker.ImagePushOptions{RegistryAuth: encoded},
		)
		if pushErr != nil {
			t.Logf("push %s: %v", reference, pushErr)

			return false
		}

		defer func() { _ = body.Close() }()

		// The push stream reports its failures in the body, not in the call's error, so a stream
		// that carried an error means the push did not happen however clean the return looked.
		out, readErr := io.ReadAll(body)
		if readErr != nil {
			t.Logf("read the push stream for %s: %v", reference, readErr)

			return false
		}

		if strings.Contains(string(out), `"error"`) {
			t.Logf("push %s reported: %s", reference, string(out))

			return false
		}

		return true
	}, registryWait, 2*time.Second, "the image could not be pushed to the private registry")
}

// inlineAuthConfig is the Docker config a credentialed invocation gets: only `auths`, only inline
// material. Anything else is refused by the agent before Compose is allowed to see it.
func inlineAuthConfig(t *testing.T) string {
	t.Helper()

	config := map[string]any{
		"auths": map[string]any{
			registryHost: map[string]any{
				"auth": base64.StdEncoding.EncodeToString(
					[]byte(registryUser + ":" + registryPassword)),
			},
		},
	}

	encoded, err := json.Marshal(config)
	require.NoError(t, err, "encode the Docker config")

	return string(encoded)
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

// pushAs tags a local image into the private registry under reference and pushes it, then forgets
// the local tag so a later `--pull always` has to reach the registry.
func pushAs(t *testing.T, cli *rawdocker.Client, base, reference string) {
	t.Helper()

	ctx, cancel := opCtx()
	defer cancel()

	require.NoErrorf(t, tagImage(ctx, cli, base, reference), "tag %s as %s", base, reference)

	pushPrivateImage(t, cli, reference)

	removeImageIfPresent(t, cli, reference)
}

// tagImage points target at the local image source.
func tagImage(ctx context.Context, cli *rawdocker.Client, source, target string) error {
	_, err := cli.ImageTag(ctx, rawdocker.ImageTagOptions{Source: source, Target: target})
	if err != nil {
		return fmt.Errorf("tag %s as %s: %w", source, target, err)
	}

	return nil
}

// pushOver publishes a *different* image behind a tag some container already runs, and then points
// the node's local tag back at the image that container was created from.
//
// The restore is not cosmetic. Tagging is a local pointer, so retagging the reference would leave
// the running container's own reference resolving to an image it is not — and Docker then reports
// that container by image ID rather than by name, which the refresh preflight reads (correctly) as
// an image-reference mismatch and refuses. The registry keeps the pushed image regardless; only the
// local pointer is put back.
//
// It is put back by image ID, read before the retag, and never by a name that looks equivalent. On
// the classic image store an ID is the config digest, so the image the container was pulled from
// and the same content under its original name share one ID. Under the containerd store (the
// default from Docker 29) an ID is the manifest or index digest: a single-platform image pulled back
// from this registry and the multi-platform index it was pushed from carry the same content but are
// two images, and restoring the tag from the original name would point it at the wrong one.
func pushOver(t *testing.T, cli *rawdocker.Client, base, reference string) {
	t.Helper()

	ctx, cancel := opCtx()
	defer cancel()

	running, err := cli.ImageInspect(ctx, reference)
	require.NoErrorf(t, err, "inspect %s before retagging it", reference)

	require.NoErrorf(t, tagImage(ctx, cli, base, reference), "tag %s as %s", base, reference)

	pushPrivateImage(t, cli, reference)

	require.NoErrorf(t, tagImage(ctx, cli, running.ID, reference),
		"restore %s to %s", reference, running.ID)
}

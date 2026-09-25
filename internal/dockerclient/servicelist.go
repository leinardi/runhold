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

package dockerclient

// The one Engine API request this package sends itself rather than through the SDK.
//
// A service can still declare its networks in the deprecated top-level Spec.Networks: services
// created by clients older than API 1.44 do, and a daemon older than Docker 29 reports them that
// way. The SDK this package is built on no longer has that field, so a service list decoded by it
// alone would lose those attachments -- and a network used only by such a service would look unused
// to the consumer projection and to removal. So the list is fetched once, raw, and the same bytes
// are decoded twice: into the SDK's types for everything else, and into a small shim holding only
// the legacy targets.
//
// It is the same single request the SDK would have made, sent over the SDK's own connection (its
// exported Dialer: TLS and unix sockets are handled there), to the path the SDK would have built.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path"
	"strings"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/containerd/errdefs/pkg/errhttp"
	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"
)

const (
	// rawIdleTimeout matches the SDK's own transport, so the raw connection is held no longer than
	// the SDK would hold its own.
	rawIdleTimeout = 30 * time.Second
	// maxErrorBody bounds how much of a failed response is read for its message, as the SDK does.
	maxErrorBody = 1 << 20
)

// newRawHTTPClient is an HTTP client whose every connection comes from the SDK client's dialer. It
// speaks plain HTTP to client.DummyHost over that connection, which is how the Docker CLI's
// dial-stdio uses the same dialer: the dialer has already done whatever TLS the host needs.
func newRawHTTPClient(docker *client.Client) *http.Client {
	dial := docker.Dialer()

	return &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return dialWithContext(ctx, dial)
			},
			MaxIdleConns:    1,
			IdleConnTimeout: rawIdleTimeout,
		},
		CheckRedirect: client.CheckRedirect,
	}
}

// dialWithContext bounds dial by ctx. The SDK's dialer honors the context for a plain tcp or unix
// host, through its transport's DialContext, but a TLS host falls back to tls.Dial, which takes no
// context: an unresponsive TLS host would otherwise hold ListServices for as long as the operating
// system waits. A connection that arrives after ctx ended is closed.
func dialWithContext(
	ctx context.Context,
	dial func(context.Context) (net.Conn, error),
) (net.Conn, error) {
	type dialed struct {
		conn net.Conn
		err  error
	}

	done := make(chan dialed, 1)

	go func() {
		conn, err := dial(ctx)
		done <- dialed{conn: conn, err: err}
	}()

	select {
	case result := <-done:
		if result.err != nil {
			return nil, fmt.Errorf("dial docker host: %w", result.err)
		}

		return result.conn, nil
	case <-ctx.Done():
		go func() {
			if late := <-done; late.conn != nil {
				_ = late.conn.Close()
			}
		}()

		return nil, fmt.Errorf("dial docker host: %w", ctx.Err())
	}
}

// rawService is one service from the raw list: the SDK's view of it, and the network targets the
// SDK's types cannot carry.
type rawService struct {
	service swarm.Service
	// legacyTargets are the deprecated top-level Spec.Networks targets, joined by
	// PreviousSpec.Networks while a rollout is still in flight -- the same gate specsInUse applies
	// to the typed previous spec.
	legacyTargets []string
}

// rawServiceList is GET /services?status=true, decoded into the SDK's types and once more for the
// legacy network targets.
func (cli *Client) rawServiceList(ctx context.Context) ([]rawService, error) {
	version, err := cli.negotiatedVersion(ctx)
	if err != nil {
		return nil, err
	}

	hostURL, err := client.ParseHostURL(cli.docker.DaemonHost())
	if err != nil {
		return nil, fmt.Errorf("parse docker host: %w", err)
	}

	// The same path the SDK builds (getAPIPath): a DOCKER_HOST such as tcp://host/prefix keeps its
	// path, and the SDK does not expose it any other way.
	apiPath := path.Join(hostURL.Path, "/v"+strings.TrimPrefix(version, "v"), "/services")

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		"http://"+client.DummyHost+apiPath+"?status=true",
		http.NoBody,
	)
	if err != nil {
		return nil, fmt.Errorf("build service list request: %w", err)
	}

	// The Host header the SDK sends (buildRequest): the daemon's own address for a tcp host, which
	// a reverse proxy in front of the daemon may route or check by, and client.DummyHost, already
	// in the URL, for a socket.
	if hostURL.Scheme != "unix" && hostURL.Scheme != "npipe" {
		req.Host = hostURL.Host
	}

	resp, err := cli.raw.Do(req)
	if err != nil {
		return nil, fmt.Errorf("service list: %w", err)
	}

	defer func() { _ = resp.Body.Close() }()

	// The SDK's own threshold: below 400 is not a daemon error.
	if resp.StatusCode >= http.StatusBadRequest {
		return nil, fmt.Errorf("service list: %w", daemonErrorFrom(resp))
	}

	var items []json.RawMessage

	err = json.NewDecoder(resp.Body).Decode(&items)
	if err != nil {
		return nil, fmt.Errorf("decode service list: %w", err)
	}

	services := make([]rawService, 0, len(items))

	for _, item := range items {
		decoded, decodeErr := decodeRawService(item)
		if decodeErr != nil {
			return nil, decodeErr
		}

		services = append(services, decoded)
	}

	return services, nil
}

// decodeRawService decodes one service twice: into the SDK's type, and into the shim that holds
// only its legacy targets.
func decodeRawService(item json.RawMessage) (rawService, error) {
	var out rawService

	err := json.Unmarshal(item, &out.service)
	if err != nil {
		return rawService{}, fmt.Errorf("decode service: %w", err)
	}

	var shim legacyNetworkShim

	err = json.Unmarshal(item, &shim)
	if err != nil {
		return rawService{}, fmt.Errorf("decode service networks: %w", err)
	}

	out.legacyTargets = shim.Spec.targets()

	if shim.PreviousSpec != nil && rolloutInFlight(&out.service) {
		out.legacyTargets = append(out.legacyTargets, shim.PreviousSpec.targets()...)
	}

	return out, nil
}

// The Engine API's own field names, which the daemon's bytes carry: musttag wants a tag on a
// decoded struct, and tagliatelle's camelCase is not what the daemon sends.
//
//nolint:tagliatelle // the Engine API's own field names, which the daemon's bytes carry
type (
	// legacyNetworkShim is the part of a service the SDK's types no longer carry: the deprecated
	// top-level Networks of its spec and of its previous spec.
	legacyNetworkShim struct {
		Spec         legacyNetworkSpec  `json:"Spec"`
		PreviousSpec *legacyNetworkSpec `json:"PreviousSpec"`
	}

	legacyNetworkSpec struct {
		Networks []struct {
			Target string `json:"Target"`
		} `json:"Networks"`
	}
)

// targets returns the Target of every legacy attachment, in the spec's order.
func (spec *legacyNetworkSpec) targets() []string {
	targets := make([]string, 0, len(spec.Networks))

	for _, attachment := range spec.Networks {
		targets = append(targets, attachment.Target)
	}

	return targets
}

// orNull stands in JSON null for a member that was absent, which decodes to the zero value.
func orNull(member json.RawMessage) json.RawMessage {
	if member == nil {
		return json.RawMessage("null")
	}

	return member
}

// negotiatedVersion negotiates the API version once, the way the SDK does on its own first
// request, and returns it. A failed ping leaves the latch open so the next call tries again, and
// after the first success no call pings at all -- the list stays one request.
func (cli *Client) negotiatedVersion(ctx context.Context) (string, error) {
	cli.negotiateMu.Lock()
	defer cli.negotiateMu.Unlock()

	if !cli.negotiated {
		_, err := cli.docker.Ping(ctx, client.PingOptions{NegotiateAPIVersion: true})
		if err != nil {
			return "", fmt.Errorf("negotiate API version: %w", err)
		}

		cli.negotiated = true
	}

	return cli.docker.ClientVersion(), nil
}

// daemonError is a failed Engine API response, classified the way the SDK classifies one: the
// status maps to a containerd errdefs class, so cerrdefs.IsNotFound and friends answer the same
// for this request as for any the SDK sent.
type daemonError struct {
	message string
	class   error
}

func (err *daemonError) Error() string { return err.message }

func (err *daemonError) Is(target error) bool { return errors.Is(err.class, target) }

// daemonErrorFrom mirrors the SDK's own reading of a failed response (checkResponseErr and
// httpErrorFromStatusCode in client v0.6.0): the JSON body's message, or the plain body, as
// "Error response from daemon: ...", and the class errhttp names for the status, falling back by
// status range where it names none.
func daemonErrorFrom(resp *http.Response) error {
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))

	class := errhttp.ToNative(resp.StatusCode)
	if class == nil {
		switch {
		case resp.StatusCode >= http.StatusBadRequest && resp.StatusCode < http.StatusInternalServerError:
			class = cerrdefs.ErrInvalidArgument
		case resp.StatusCode >= http.StatusInternalServerError:
			class = cerrdefs.ErrInternal
		default:
			class = cerrdefs.ErrUnknown
		}
	}

	switch {
	case readErr != nil:
		return &daemonError{message: "read error response: " + readErr.Error(), class: class}
	case len(body) == 0:
		return &daemonError{
			message: "request returned " + resp.Status +
				"; check if the server supports the requested API version",
			class: class,
		}
	case resp.Header.Get("Content-Type") != "application/json":
		return &daemonError{
			message: "Error response from daemon: " + strings.TrimSpace(string(body)),
			class:   class,
		}
	}

	var decoded map[string]json.RawMessage

	var text string

	if json.Unmarshal(body, &decoded) != nil ||
		json.Unmarshal(orNull(decoded["message"]), &text) != nil {
		return &daemonError{message: "error reading JSON error response", class: class}
	}

	if text == "" {
		return &daemonError{
			message: fmt.Sprintf(
				"Error response from daemon: API returned a %d (%s) but provided no error-message",
				resp.StatusCode,
				http.StatusText(resp.StatusCode),
			),
			class: class,
		}
	}

	return &daemonError{
		message: "Error response from daemon: " + strings.TrimSpace(text),
		class:   class,
	}
}

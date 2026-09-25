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

// The request recorder behind the wire pins in wirepin_internal_test.go and
// computedpin_internal_test.go.
//
// It deliberately imports nothing from the Docker SDK: canned responses are the daemon's own JSON,
// written out by hand, and what is recorded is the bytes the client put on the wire. That is what
// lets the same pins run unchanged whichever SDK this package is built against, which is the whole
// point of having them -- a pin that had to be rewritten along with the client could not say the
// client still sends what it used to.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
)

// pinnedAPIVersion is what the fake engine negotiates: Docker 27.x, the engine the integration
// suite runs, whose response shapes the canned bodies follow.
const pinnedAPIVersion = "1.47"

// cannedResponse is one fixed answer from the fake engine.
type cannedResponse struct {
	status int
	// contentType defaults to application/json when a body is set.
	contentType string
	body        string
	// hijack answers with 101 and keeps the connection, as the daemon does for exec start.
	hijack bool
}

func jsonResponse(body string) cannedResponse {
	return cannedResponse{status: http.StatusOK, body: body}
}

func noContent() cannedResponse {
	return cannedResponse{status: http.StatusNoContent}
}

// recordedRequest is one request as the daemon received it, with the API version prefix removed.
type recordedRequest struct {
	method string
	path   string
	query  url.Values
	// body is the canonical JSON of the request body, or empty when there was none.
	body string
	// registryAuth is whether the request carried an X-Registry-Auth header. Only its presence is
	// kept: a pin has no business holding a credential.
	registryAuth bool
}

// String renders a request the way the pins spell them: method, path, the query with its keys
// sorted and every filters value canonicalized, the body, and a marker for a registry credential.
func (req recordedRequest) String() string {
	var out strings.Builder

	out.WriteString(req.method + " " + req.path)

	keys := make([]string, 0, len(req.query))
	for key := range req.query {
		keys = append(keys, key)
	}

	slices.Sort(keys)

	separator := "?"

	for _, key := range keys {
		for _, value := range req.query[key] {
			if key == "filters" {
				value = canonicalJSON(value)
			}

			out.WriteString(separator + key + "=" + value)
			separator = "&"
		}
	}

	if req.body != "" {
		out.WriteString(" " + req.body)
	}

	if req.registryAuth {
		out.WriteString(" +X-Registry-Auth")
	}

	return out.String()
}

// canonicalJSON re-encodes a JSON document with sorted object keys, no insignificant whitespace,
// numbers exactly as written, and no HTML escaping, so two encoders' output of the same value
// compare equal. A value that is not JSON is returned as it is, which the comparison then shows.
func canonicalJSON(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return raw
	}

	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()

	var value any

	err := decoder.Decode(&value)
	if err != nil {
		return raw
	}

	var out bytes.Buffer

	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)

	err = encoder.Encode(value)
	if err != nil {
		return raw
	}

	return strings.TrimSuffix(out.String(), "\n")
}

// recordingEngine is a fake Engine API that answers from a fixed table and records every request
// except the version negotiation.
type recordingEngine struct {
	routes map[string]cannedResponse

	mu       sync.Mutex
	requests []recordedRequest
}

func (engine *recordingEngine) ServeHTTP(resp http.ResponseWriter, req *http.Request) {
	path := apiVersionPrefix.ReplaceAllString(req.URL.Path, "")

	// Negotiation is not part of any pin: when and how often the client pings is its own business,
	// and nothing about it reaches a container.
	if path == "/_ping" {
		resp.Header().Set("Api-Version", pinnedAPIVersion)
		resp.Header().Set("Ostype", "linux")
		_, _ = resp.Write([]byte("OK"))

		return
	}

	body, _ := io.ReadAll(req.Body)

	engine.mu.Lock()
	engine.requests = append(engine.requests, recordedRequest{
		method:       req.Method,
		path:         path,
		query:        req.URL.Query(),
		body:         canonicalJSON(string(body)),
		registryAuth: req.Header.Get("X-Registry-Auth") != "",
	})
	engine.mu.Unlock()

	canned, ok := engine.routes[req.Method+" "+path]
	if !ok {
		resp.Header().Set("Content-Type", "application/json")
		resp.WriteHeader(http.StatusNotFound)
		// The recorded request already names what was asked for; the body stays constant so
		// nothing from the request is echoed back.
		_, _ = resp.Write([]byte(`{"message":"no canned response"}`))

		return
	}

	if canned.hijack {
		hijackExecStream(resp)

		return
	}

	contentType := canned.contentType
	if contentType == "" && canned.body != "" {
		contentType = "application/json"
	}

	if contentType != "" {
		resp.Header().Set("Content-Type", contentType)
	}

	resp.WriteHeader(canned.status)
	_, _ = resp.Write([]byte(canned.body))
}

// hijackExecStream answers an exec start the way the daemon does: 101, then a raw stream on the
// bare connection. Nothing is written on it; the connection is held until the client closes it.
func hijackExecStream(resp http.ResponseWriter) {
	hijacker, ok := resp.(http.Hijacker)
	if !ok {
		http.Error(resp, "hijack unsupported", http.StatusInternalServerError)

		return
	}

	conn, buffered, err := hijacker.Hijack()
	if err != nil {
		return
	}

	_, _ = buffered.WriteString("HTTP/1.1 101 UPGRADED\r\n" +
		"Content-Type: application/vnd.docker.raw-stream\r\n" +
		"Connection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
	_ = buffered.Flush()

	go func() {
		defer func() { _ = conn.Close() }()

		_, _ = io.Copy(io.Discard, bufio.NewReader(conn))
	}()
}

// recorded returns every request so far, each normalized by the wire allowances, as pin strings.
func (engine *recordingEngine) recorded() []string {
	engine.mu.Lock()
	defer engine.mu.Unlock()

	out := make([]string, 0, len(engine.requests))

	for _, req := range engine.requests {
		out = append(out, applyWireAllowances(req).String())
	}

	return out
}

// newRecordingClient starts a fake engine answering from routes and returns a client built the
// way production builds one for an explicit host.
func newRecordingClient(
	t *testing.T,
	routes map[string]cannedResponse,
) (*Client, *recordingEngine) {
	t.Helper()

	engine := &recordingEngine{routes: routes}

	srv := httptest.NewServer(engine)
	t.Cleanup(srv.Close)

	cli, err := NewWithHost("tcp://" + srv.Listener.Addr().String())
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	t.Cleanup(func() { _ = cli.Close() })

	return cli, engine
}

// wireAllowance is one difference between what two SDK versions put on the wire that is known to
// leave the daemon's behavior unchanged. It rewrites a recorded request into the form the pins
// hold, and only when the difference is exactly its own.
//
// The table below is closed. A later commit may add an entry only together with the evidence that
// the daemon treats both forms the same, written into the entry itself; an allowance with no
// evidence is a pin quietly switched off.
type wireAllowance struct {
	id       string
	evidence string
	apply    func(req *recordedRequest)
}

// wireAllowances are W3 to W6 of the Docker SDK v29 migration plan. The rest of that plan's list is
// out of the recorder's sight on purpose: the version prefix (W1) is stripped before anything is
// compared, W2 is the one intended change and has its own test, and the events Accept header (W7)
// and the User-Agent (W8) are headers no pin records.
var wireAllowances = []wireAllowance{
	{
		id: "W3",
		evidence: "exec create without a Detach key: the daemon decodes the body into a struct " +
			"whose zero value is false, so an absent key and false are the same request",
		apply: func(req *recordedRequest) {
			if req.method != http.MethodPost || !strings.HasSuffix(req.path, "/exec") ||
				!strings.HasPrefix(req.path, "/containers/") {
				return
			}

			req.body = withDefaultKey(req.body, "Detach", false)
		},
	},
	{
		id: "W4",
		evidence: "build-cache prune without an empty filters parameter: the daemon parses an " +
			"absent filters value exactly as an empty one",
		apply: func(req *recordedRequest) {
			if req.method != http.MethodPost || req.path != "/build/prune" ||
				req.query.Has("filters") {
				return
			}

			req.query = withQueryValue(req.query, "filters", "")
		},
	},
	{
		id: "W5",
		evidence: "container and service logs without tail when the caller asked for all: the " +
			"daemon's default for both endpoints is all, and a numeric tail is still sent",
		apply: func(req *recordedRequest) {
			if req.method != http.MethodGet || !strings.HasSuffix(req.path, "/logs") ||
				req.query.Has("tail") {
				return
			}

			if !strings.HasPrefix(req.path, "/containers/") &&
				!strings.HasPrefix(req.path, "/services/") {
				return
			}

			req.query = withQueryValue(req.query, "tail", "all")
		},
	},
	{
		id: "W6",
		evidence: "disk usage with verbose=1: API 1.52+ needs it to fill the per-object lists, and " +
			"a daemon on an older API ignores a query parameter it does not know",
		apply: func(req *recordedRequest) {
			if req.method != http.MethodGet || req.path != "/system/df" ||
				req.query.Get("verbose") != "1" {
				return
			}

			query := cloneQuery(req.query)
			query.Del("verbose")
			req.query = query
		},
	},
}

func applyWireAllowances(req recordedRequest) recordedRequest {
	req.query = cloneQuery(req.query)

	for _, allowance := range wireAllowances {
		allowance.apply(&req)
	}

	return req
}

func cloneQuery(query url.Values) url.Values {
	out := make(url.Values, len(query))
	for key, values := range query {
		out[key] = slices.Clone(values)
	}

	return out
}

func withQueryValue(query url.Values, key, value string) url.Values {
	out := cloneQuery(query)
	out.Set(key, value)

	return out
}

// withDefaultKey adds key with value to a canonical JSON object that lacks it.
func withDefaultKey(body, key string, value any) string {
	decoder := json.NewDecoder(strings.NewReader(body))
	decoder.UseNumber()

	var object map[string]any

	err := decoder.Decode(&object)
	if err != nil || object == nil {
		return body
	}

	if _, present := object[key]; present {
		return body
	}

	object[key] = value

	encoded, err := json.Marshal(object)
	if err != nil {
		return body
	}

	return canonicalJSON(string(encoded))
}

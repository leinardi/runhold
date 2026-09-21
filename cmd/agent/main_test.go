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

package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/buildinfo"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/transport/wire"
)

func selfSignedCAPEM(t *testing.T) []byte {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
	}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}

	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

// selfSignedServerCert generates a self-signed cert/key pair valid for 127.0.0.1 (what
// httptest's TLS servers listen on) and returns both the tls.Certificate (for the server) and
// its PEM encoding (for use as the agent's configured controller.tls.ca_file).
func selfSignedServerCert(t *testing.T) (cert tls.Certificate, certPEM []byte) {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test-controller"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
	}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}

	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})

	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}

	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	cert, err = tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}

	return cert, certPEM
}

func agentCfg(caFile string, skipVerify bool) *config.AgentConfig {
	cfg := &config.AgentConfig{}
	cfg.Controller.TLS.CAFile = caFile
	cfg.Controller.TLS.SkipVerify = skipVerify

	return cfg
}

func TestBuildTLSConfig_NoCA_NoSkipVerify(t *testing.T) {
	t.Parallel()

	tlsCfg, err := buildTLSConfig(agentCfg("", false))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if tlsCfg.InsecureSkipVerify {
		t.Error("InsecureSkipVerify should be false")
	}

	if tlsCfg.RootCAs != nil {
		t.Error("RootCAs should be nil when no CA file provided")
	}
}

func TestBuildTLSConfig_ValidCA(t *testing.T) {
	t.Parallel()
	pemBytes := selfSignedCAPEM(t)

	f, err := os.CreateTemp(t.TempDir(), "ca-*.pem")
	if err != nil {
		t.Fatal(err)
	}

	_, err = f.Write(pemBytes)
	if err != nil {
		t.Fatal(err)
	}

	f.Close()

	tlsCfg, err := buildTLSConfig(agentCfg(f.Name(), false))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if tlsCfg.RootCAs == nil {
		t.Error("RootCAs should be populated from valid PEM CA file")
	}

	if tlsCfg.InsecureSkipVerify {
		t.Error("InsecureSkipVerify should be false when CA file is provided")
	}
}

func TestBuildTLSConfig_InvalidCAPath(t *testing.T) {
	t.Parallel()

	_, err := buildTLSConfig(agentCfg("/nonexistent/path/ca.pem", false))
	if err == nil {
		t.Fatal("expected error for invalid CA path, got nil")
	}

	if !strings.Contains(err.Error(), "read TLS CA file") {
		t.Errorf("error %q should contain 'read TLS CA file'", err.Error())
	}
}

func TestBuildTLSConfig_MalformedPEM(t *testing.T) {
	t.Parallel()

	f, err := os.CreateTemp(t.TempDir(), "bad-ca-*.pem")
	if err != nil {
		t.Fatal(err)
	}

	_, err = f.WriteString("not valid PEM data\n")
	if err != nil {
		t.Fatal(err)
	}

	f.Close()

	_, err = buildTLSConfig(agentCfg(f.Name(), false))
	if err == nil {
		t.Fatal("expected error for malformed PEM, got nil")
	}
}

func TestBuildTLSConfig_SkipVerifyAndCA(t *testing.T) {
	t.Parallel()
	pemBytes := selfSignedCAPEM(t)

	f, err := os.CreateTemp(t.TempDir(), "ca-*.pem")
	if err != nil {
		t.Fatal(err)
	}

	_, err = f.Write(pemBytes)
	if err != nil {
		t.Fatal(err)
	}

	f.Close()

	tlsCfg, err := buildTLSConfig(agentCfg(f.Name(), true))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if tlsCfg.InsecureSkipVerify {
		t.Error("InsecureSkipVerify should be false — CA file takes precedence")
	}

	if tlsCfg.RootCAs == nil {
		t.Error("RootCAs should be populated")
	}
}

// enrollTestServer starts a TLS test server (self-signed, valid for 127.0.0.1) exposing
// POST /api/agents/enroll, and returns it alongside the PEM bytes of its certificate (for use as
// controller.tls.ca_file) written to a temp file.
func enrollTestServer(t *testing.T) (srv *httptest.Server, caFile string) {
	t.Helper()

	cert, certPEM := selfSignedServerCert(t)

	mux := http.NewServeMux()
	mux.HandleFunc("/api/agents/enroll", func(w http.ResponseWriter, r *http.Request) {
		var reqBody enrollRequestBody

		// The bootstrap token travels as the bearer token, never in the body.
		err := json.NewDecoder(r.Body).Decode(&reqBody)
		if err != nil || r.Header.Get("Authorization") != "Bearer test-bootstrap-token" {
			w.WriteHeader(http.StatusUnauthorized)

			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(enrollResponseBody{AgentID: "agent-1", AgentToken: "tok-1"})
	})

	server := httptest.NewUnstartedServer(mux)
	server.TLS = &tls.Config{
		Certificates: []tls.Certificate{cert},
	}
	server.StartTLS()

	t.Cleanup(server.Close)

	f, err := os.CreateTemp(t.TempDir(), "controller-ca-*.pem")
	if err != nil {
		t.Fatal(err)
	}

	_, err = f.Write(certPEM)
	if err != nil {
		t.Fatal(err)
	}

	f.Close()

	return server, f.Name()
}

// TestEnroll_SucceedsWithConfiguredCA guards the fix for a bug where enroll() used
// http.DefaultClient instead of the agent's configured controller.tls settings: a fresh agent
// could not enroll against a controller presenting a private/self-signed certificate even when
// controller.tls.ca_file was correctly configured to trust it, because the enrollment HTTP call
// never used that configuration — only the later WebSocket dial did. With the fix, enroll() must
// build its client from the same buildTLSConfig(cfg) used for the WebSocket connection.
func TestEnroll_SucceedsWithConfiguredCA(t *testing.T) {
	t.Parallel()

	server, caFile := enrollTestServer(t)

	cfg := agentCfg(caFile, false)
	cfg.Controller.URL = server.URL
	cfg.Controller.BootstrapToken = "test-bootstrap-token"

	tlsCfg, err := buildTLSConfig(cfg)
	if err != nil {
		t.Fatalf("build TLS config: %v", err)
	}

	state, err := enroll(context.Background(), cfg, nil, tlsCfg)
	if err != nil {
		t.Fatalf("enroll: %v", err)
	}

	if state.AgentID != "agent-1" || state.Token != "tok-1" {
		t.Errorf("state = %+v, want {AgentID: agent-1, Token: tok-1}", state)
	}
}

// TestEnroll_FailsWithoutConfiguredCA is the negative counterpart: without a trusted CA, the
// self-signed controller cert must be rejected, same as any other TLS client — confirming the
// success in TestEnroll_SucceedsWithConfiguredCA is actually due to the configured CA taking
// effect, not TLS verification being skipped some other way.
func TestEnroll_FailsWithoutConfiguredCA(t *testing.T) {
	t.Parallel()

	server, _ := enrollTestServer(t)

	cfg := agentCfg("", false)
	cfg.Controller.URL = server.URL
	cfg.Controller.BootstrapToken = "test-bootstrap-token"

	tlsCfg, err := buildTLSConfig(cfg)
	if err != nil {
		t.Fatalf("build TLS config: %v", err)
	}

	_, err = enroll(context.Background(), cfg, nil, tlsCfg)
	if err == nil {
		t.Fatal("expected enroll to fail against an untrusted self-signed cert, got nil error")
	}

	// A handshake failure happens before the request is handed to the connection: the controller
	// saw nothing, so there is nothing to revoke, and a misconfigured CA is not fixed by waiting.
	var attemptErr *enrollError
	if !errors.As(err, &attemptErr) || attemptErr.retryable ||
		errors.Is(err, errEnrollOutcomeUnknown) {
		t.Errorf(
			"err = %v, want a fatal failure that does not claim a possibly recorded enrollment",
			err,
		)
	}
}

var errNoEngine = errors.New("no engine")

// TestBuildHelloReportsTheBuild: the console compares each agent's build with the controller's, so
// the hello has to say which one this is — with or without a reachable Docker engine.
func TestBuildHelloReportsTheBuild(t *testing.T) {
	withEngine := buildHello(&dockerclient.EngineInfo{Hostname: "castor"}, nil)
	withoutEngine := buildHello(nil, errNoEngine)

	for _, hello := range []*wire.HelloPayload{withEngine, withoutEngine} {
		if hello.Version != buildinfo.Version() {
			t.Errorf("hello version = %q, want %q", hello.Version, buildinfo.Version())
		}
	}
}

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
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/config"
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

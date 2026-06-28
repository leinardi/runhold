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

package config_test

import (
	"fmt"
	"os"
	"testing"

	"github.com/leinardi/runhold/internal/config"
)

func TestLoadAgent_Defaults(t *testing.T) {
	t.Parallel()

	cfg, err := config.LoadAgent("")
	if err != nil {
		t.Fatalf("LoadAgent: %v", err)
	}

	if cfg.Controller.URL != "ws://localhost:8080" {
		t.Errorf("default URL = %q, want ws://localhost:8080", cfg.Controller.URL)
	}

	if cfg.Controller.TLS.SkipVerify {
		t.Error("default TLS.SkipVerify should be false")
	}

	if cfg.Controller.TLS.CAFile != "" {
		t.Errorf("default TLS.CAFile = %q, want empty", cfg.Controller.TLS.CAFile)
	}
}

func TestLoadAgent_TLSFromYAML(t *testing.T) {
	t.Parallel()

	yaml := `
controller:
  url: "wss://controller.example.com"
  tls:
    ca_file: "/etc/runhold/ca.pem"
    skip_verify: false
`

	tmp := t.TempDir() + "/agent.yaml"

	err := writeFile(tmp, yaml)
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := config.LoadAgent(tmp)
	if err != nil {
		t.Fatalf("LoadAgent: %v", err)
	}

	if cfg.Controller.TLS.CAFile != "/etc/runhold/ca.pem" {
		t.Errorf("TLS.CAFile = %q, want /etc/runhold/ca.pem", cfg.Controller.TLS.CAFile)
	}

	if cfg.Controller.TLS.SkipVerify {
		t.Error("TLS.SkipVerify should be false")
	}
}

func TestLoadAgent_TLSSkipVerify(t *testing.T) {
	t.Parallel()

	yaml := `
controller:
  tls:
    skip_verify: true
`

	tmp := t.TempDir() + "/agent.yaml"

	err := writeFile(tmp, yaml)
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := config.LoadAgent(tmp)
	if err != nil {
		t.Fatalf("LoadAgent: %v", err)
	}

	if !cfg.Controller.TLS.SkipVerify {
		t.Error("TLS.SkipVerify should be true")
	}
}

func writeFile(path, content string) error {
	err := os.WriteFile(path, []byte(content), 0o600)
	if err != nil {
		return fmt.Errorf("write file %q: %w", path, err)
	}

	return nil
}

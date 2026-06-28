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

package config

import "fmt"

const defaultAgentConfigYAML = `
controller:
  url: "ws://localhost:8080"
  bootstrap_token: ""
  tls:
    ca_file: ""
    skip_verify: false
log:
  format: plain
  level: info
  include_time: true
data_dir: /var/lib/runhold/agent
`

// ControllerTLSConfig holds TLS options for the controller connection.
type ControllerTLSConfig struct {
	// CAFile is the path to a PEM-encoded CA certificate used to verify the controller's TLS certificate.
	// Use this for self-signed or internal CA deployments instead of skip_verify.
	CAFile     string `koanf:"ca_file"`
	SkipVerify bool   `koanf:"skip_verify"`
}

// ControllerConnectionConfig holds settings for connecting to the controller.
type ControllerConnectionConfig struct {
	URL            string              `koanf:"url"`
	BootstrapToken string              `koanf:"bootstrap_token"`
	TLS            ControllerTLSConfig `koanf:"tls"`
}

// AgentConfig is the root configuration for the agent binary.
type AgentConfig struct {
	Controller ControllerConnectionConfig `koanf:"controller"`
	Log        LogConfig                  `koanf:"log"`
	DataDir    string                     `koanf:"data_dir"`
}

// LoadAgent builds an AgentConfig from defaults, an optional YAML file, and environment variables.
func LoadAgent(configPath string) (*AgentConfig, error) {
	kfg, err := loadKoanf(defaultAgentConfigYAML, configPath)
	if err != nil {
		return nil, fmt.Errorf("load agent config: %w", err)
	}

	var cfg AgentConfig

	err = kfg.Unmarshal("", &cfg)
	if err != nil {
		return nil, fmt.Errorf("unmarshal agent config: %w", err)
	}

	return &cfg, nil
}

/*
 * Copyright 2026 Roberto Leinardi.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     https://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package config

import (
	"fmt"
	"os"
	"strings"

	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/env"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/providers/rawbytes"
	"github.com/knadh/koanf/v2"
)

const (
	envPrefix       = "DRIFTLOCK_"
	envHierarchySep = "__"
)

const defaultConfigYAML = `
server:
  addr: ":8080"
  shutdown_timeout: 30
log:
  format: plain
  level: info
  include_time: true
db:
  path: driftlock.db
`

// ServerConfig holds HTTP server settings.
type ServerConfig struct {
	Addr            string `koanf:"addr"`
	ShutdownTimeout int    `koanf:"shutdown_timeout"`
}

// LogConfig holds logging settings.
type LogConfig struct {
	Format      string `koanf:"format"`
	Level       string `koanf:"level"`
	IncludeTime bool   `koanf:"include_time"`
}

// DBConfig holds database settings.
type DBConfig struct {
	Path string `koanf:"path"`
}

// Config is the root configuration object.
type Config struct {
	Server ServerConfig `koanf:"server"`
	Log    LogConfig    `koanf:"log"`
	DB     DBConfig     `koanf:"db"`
}

// Load builds a Config from defaults, an optional YAML file, and environment variables.
// configPath may be empty; in that case only defaults and env vars are used.
func Load(configPath string) (*Config, error) {
	kfg := koanf.New(".")

	err := kfg.Load(rawbytes.Provider([]byte(defaultConfigYAML)), yaml.Parser())
	if err != nil {
		return nil, fmt.Errorf("load config defaults: %w", err)
	}

	if configPath != "" {
		_, statErr := os.Stat(configPath)
		if statErr == nil {
			err = kfg.Load(file.Provider(configPath), yaml.Parser())
			if err != nil {
				return nil, fmt.Errorf("load config file %q: %w", configPath, err)
			}
		}
	}

	err = kfg.Load(env.Provider(envPrefix, ".", func(rawKey string) string {
		key := strings.TrimPrefix(rawKey, envPrefix)
		key = strings.ToLower(key)

		return strings.ReplaceAll(key, envHierarchySep, ".")
	}), nil)
	if err != nil {
		return nil, fmt.Errorf("load config from env: %w", err)
	}

	var cfg Config

	err = kfg.Unmarshal("", &cfg)
	if err != nil {
		return nil, fmt.Errorf("unmarshal config: %w", err)
	}

	return &cfg, nil
}

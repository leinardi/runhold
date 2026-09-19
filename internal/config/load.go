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
	envPrefix       = "RUNHOLD_"
	envHierarchySep = "__"
)

// Load builds a Config from defaults, an optional YAML file, and environment variables.
// configPath may be empty; in that case only defaults and env vars are used, and the result still
// has to pass validation — auth.mode has no default, so RUNHOLD_AUTH__MODE must then be set. A
// non-empty configPath that does not exist is an error.
func Load(configPath string) (*Config, error) {
	kfg, err := loadKoanf(defaultConfigYAML, configPath)
	if err != nil {
		return nil, fmt.Errorf("load controller config: %w", err)
	}

	var cfg Config

	err = kfg.Unmarshal("", &cfg)
	if err != nil {
		return nil, fmt.Errorf("unmarshal controller config: %w", err)
	}

	err = validateAll(&cfg)
	if err != nil {
		return nil, err
	}

	return &cfg, nil
}

// loadKoanf returns a koanf instance seeded with defaults, then overridden by an optional
// config file and finally by environment variables prefixed with RUNHOLD_.
func loadKoanf(defaultsYAML, configPath string) (*koanf.Koanf, error) {
	kfg := koanf.New(".")

	err := kfg.Load(rawbytes.Provider([]byte(defaultsYAML)), yaml.Parser())
	if err != nil {
		return nil, fmt.Errorf("load defaults: %w", err)
	}

	// A path that was given but cannot be read is an error, never a silent fall-back to defaults:
	// the file is where the operator put auth and every other policy, and starting without it
	// would run the controller on settings nobody chose.
	if configPath != "" {
		_, statErr := os.Stat(configPath)
		if statErr != nil {
			return nil, fmt.Errorf("config file %q: %w", configPath, statErr)
		}

		err = kfg.Load(file.Provider(configPath), yaml.Parser())
		if err != nil {
			return nil, fmt.Errorf("load config file %q: %w", configPath, err)
		}
	}

	err = kfg.Load(env.ProviderWithValue(envPrefix, ".", func(rawKey, value string) (string, any) {
		key := strings.TrimPrefix(rawKey, envPrefix)
		key = strings.ToLower(key)
		key = strings.ReplaceAll(key, envHierarchySep, ".")

		// Slice-typed config fields: env vars carry them as a comma-separated list since
		// koanf/mapstructure does not split scalar env values.
		if key == "terminal.default_shells" || key == "server.trusted_proxies" {
			return key, strings.Split(value, ",")
		}

		return key, value
	}), nil)
	if err != nil {
		return nil, fmt.Errorf("load env vars: %w", err)
	}

	return kfg, nil
}

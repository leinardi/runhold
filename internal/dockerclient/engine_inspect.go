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

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/moby/moby/api/types/system"
	"github.com/moby/moby/client"

	"github.com/leinardi/runhold/internal/redact"
)

// engineInspect is the allow-listed projection of `docker info` served as a node's inspect
// document. Field names follow the Engine API so the document reads like the daemon's own.
//
// Allow-listed rather than passed through: `docker info` carries proxy URLs (which routinely embed
// credentials), the Swarm-standalone SystemStatus table and the raw security option strings, none
// of which an operator needs to identify a node, and any of which could leak a secret into the
// console, the audit log or a screenshot. Everything that is kept is additionally scrubbed of URL
// userinfo, because labels, mirrors and warnings are free text a daemon copies from its config.
//
//nolint:tagliatelle // the Engine API's own field names, which the document keeps
type engineInspect struct {
	ID                string                `json:"ID"`
	Name              string                `json:"Name"`
	ServerVersion     string                `json:"ServerVersion"`
	OSType            string                `json:"OSType"`
	OperatingSystem   string                `json:"OperatingSystem"`
	KernelVersion     string                `json:"KernelVersion"`
	Architecture      string                `json:"Architecture"`
	NCPU              int                   `json:"NCPU"`
	MemTotal          int64                 `json:"MemTotal"`
	Driver            string                `json:"Driver"`
	DriverStatus      [][2]string           `json:"DriverStatus"`
	DockerRootDir     string                `json:"DockerRootDir"`
	Containers        int                   `json:"Containers"`
	ContainersRunning int                   `json:"ContainersRunning"`
	ContainersPaused  int                   `json:"ContainersPaused"`
	ContainersStopped int                   `json:"ContainersStopped"`
	Images            int                   `json:"Images"`
	LoggingDriver     string                `json:"LoggingDriver"`
	CgroupDriver      string                `json:"CgroupDriver"`
	CgroupVersion     string                `json:"CgroupVersion"`
	DefaultRuntime    string                `json:"DefaultRuntime"`
	Runtimes          []string              `json:"Runtimes"`
	Plugins           engineInspectPlugins  `json:"Plugins"`
	Labels            []string              `json:"Labels"`
	Swarm             engineInspectSwarm    `json:"Swarm"`
	Warnings          []string              `json:"Warnings"`
	RegistryConfig    engineInspectRegistry `json:"RegistryConfig"`
}

//nolint:tagliatelle // the Engine API's own field names, which the document keeps
type engineInspectPlugins struct {
	Volume        []string `json:"Volume"`
	Network       []string `json:"Network"`
	Authorization []string `json:"Authorization"`
	Log           []string `json:"Log"`
}

//nolint:tagliatelle // the Engine API's own field names, which the document keeps
type engineInspectSwarm struct {
	LocalNodeState   string `json:"LocalNodeState"`
	ControlAvailable bool   `json:"ControlAvailable"`
	NodeID           string `json:"NodeID"`
	NodeAddr         string `json:"NodeAddr"`
	Managers         int    `json:"Managers"`
	Nodes            int    `json:"Nodes"`
}

// engineInspectRegistry keeps the registry names and mirrors, not the per-index detail: which
// registries the daemon knows about is useful, how each is configured is not needed here.
//
//nolint:tagliatelle // the Engine API's own field names, which the document keeps
type engineInspectRegistry struct {
	IndexConfigs          []string `json:"IndexConfigs"`
	Mirrors               []string `json:"Mirrors"`
	InsecureRegistryCIDRs []string `json:"InsecureRegistryCIDRs"`
}

// EngineInspect returns the sanitized `docker info` projection of the engine this client talks to.
//
// It replaces `docker node inspect` as a node's inspect document: node inspect is a manager-only
// Swarm call, so dispatched to a worker's own agent it could only fail, while every agent can
// describe its own engine.
func (cli *Client) EngineInspect(ctx context.Context) (json.RawMessage, error) {
	result, err := cli.docker.Info(ctx, client.InfoOptions{})
	if err != nil {
		return nil, fmt.Errorf("docker info: %w", err)
	}

	return sanitizeEngineInfo(&result.Info)
}

// sanitizeEngineInfo projects info onto the allow-list and scrubs URL userinfo from every string.
func sanitizeEngineInfo(info *system.Info) (json.RawMessage, error) {
	projected := projectEngineInfo(info)

	raw, err := json.Marshal(projected)
	if err != nil {
		return nil, fmt.Errorf("encode engine inspect: %w", err)
	}

	// Redacted over the generic decoded tree rather than field by field, so a string field added to
	// the allow-list later is covered without anyone remembering to add it here.
	var tree any

	err = json.Unmarshal(raw, &tree)
	if err != nil {
		return nil, fmt.Errorf("decode engine inspect: %w", err)
	}

	raw, err = json.Marshal(redactStrings(tree))
	if err != nil {
		return nil, fmt.Errorf("encode redacted engine inspect: %w", err)
	}

	return json.RawMessage(raw), nil
}

func projectEngineInfo(info *system.Info) engineInspect {
	projected := engineInspect{
		ID:                info.ID,
		Name:              info.Name,
		ServerVersion:     info.ServerVersion,
		OSType:            info.OSType,
		OperatingSystem:   info.OperatingSystem,
		KernelVersion:     info.KernelVersion,
		Architecture:      info.Architecture,
		NCPU:              info.NCPU,
		MemTotal:          info.MemTotal,
		Driver:            info.Driver,
		DriverStatus:      orEmpty(info.DriverStatus),
		DockerRootDir:     info.DockerRootDir,
		Containers:        info.Containers,
		ContainersRunning: info.ContainersRunning,
		ContainersPaused:  info.ContainersPaused,
		ContainersStopped: info.ContainersStopped,
		Images:            info.Images,
		LoggingDriver:     info.LoggingDriver,
		CgroupDriver:      info.CgroupDriver,
		CgroupVersion:     info.CgroupVersion,
		DefaultRuntime:    info.DefaultRuntime,
		Runtimes:          sortedKeys(info.Runtimes),
		Plugins: engineInspectPlugins{
			Volume:        orEmpty(info.Plugins.Volume),
			Network:       orEmpty(info.Plugins.Network),
			Authorization: orEmpty(info.Plugins.Authorization),
			Log:           orEmpty(info.Plugins.Log),
		},
		Labels:   orEmpty(info.Labels),
		Warnings: orEmpty(info.Warnings),
		Swarm: engineInspectSwarm{
			LocalNodeState:   string(info.Swarm.LocalNodeState),
			ControlAvailable: info.Swarm.ControlAvailable,
			NodeID:           info.Swarm.NodeID,
			NodeAddr:         info.Swarm.NodeAddr,
			Managers:         info.Swarm.Managers,
			Nodes:            info.Swarm.Nodes,
		},
		RegistryConfig: engineInspectRegistry{
			IndexConfigs:          []string{},
			Mirrors:               []string{},
			InsecureRegistryCIDRs: []string{},
		},
	}

	if cfg := info.RegistryConfig; cfg != nil {
		projected.RegistryConfig.IndexConfigs = sortedKeys(cfg.IndexConfigs)
		projected.RegistryConfig.Mirrors = orEmpty(cfg.Mirrors)

		for _, cidr := range cfg.InsecureRegistryCIDRs {
			// A zero netip.Prefix prints as "invalid Prefix", which is not a CIDR anyone configured.
			if cidr.IsValid() {
				projected.RegistryConfig.InsecureRegistryCIDRs = append(
					projected.RegistryConfig.InsecureRegistryCIDRs, cidr.String())
			}
		}
	}

	return projected
}

// redactStrings walks a decoded JSON tree and scrubs URL userinfo from every string value.
func redactStrings(node any) any {
	switch value := node.(type) {
	case string:
		return redact.Credentials(value)
	case []any:
		for idx := range value {
			value[idx] = redactStrings(value[idx])
		}

		return value
	case map[string]any:
		for key, child := range value {
			value[key] = redactStrings(child)
		}

		return value
	default:
		return node
	}
}

func sortedKeys[V any](entries map[string]V) []string {
	keys := make([]string, 0, len(entries))
	for key := range entries {
		keys = append(keys, key)
	}

	slices.Sort(keys)

	return keys
}

// orEmpty keeps an absent list as [] rather than null, so the document's shape never depends on
// whether the daemon had anything to report.
func orEmpty[T any](values []T) []T {
	if values == nil {
		return []T{}
	}

	return values
}

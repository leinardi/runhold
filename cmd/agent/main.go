/*
 * This file is part of DriftLock.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * DriftLock is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * DriftLock is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with DriftLock.  If not, see <http://www.gnu.org/licenses/>.
 */

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/leinardi/driftlock/internal/agentstate"
	"github.com/leinardi/driftlock/internal/config"
	"github.com/leinardi/driftlock/internal/dockerclient"
	"github.com/leinardi/driftlock/internal/logger"
	"github.com/leinardi/driftlock/internal/transport/agent"
	"github.com/leinardi/driftlock/internal/transport/wire"
)

const unexpectedHTTPStatus = "enroll: unexpected HTTP status %d"

func main() {
	err := run()
	if err != nil {
		fmt.Fprintf(os.Stderr, "agent: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	var configPath string

	flag.StringVar(&configPath, "config", "", "path to YAML config file")
	flag.Parse()

	cfg, err := config.LoadAgent(configPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	logger.Configure(cfg.Log.Format, cfg.Log.Level, cfg.Log.IncludeTime)

	log := logger.L()
	log.Info("driftlock agent starting")

	dockerCli, err := dockerclient.New()
	if err != nil {
		return fmt.Errorf("connect docker: %w", err)
	}

	defer dockerCli.Close()

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	engineInfo, err := dockerCli.Info(ctx)
	if err != nil {
		return fmt.Errorf("docker info: %w", err)
	}

	state, err := agentstate.Load(cfg.DataDir)
	if errors.Is(err, agentstate.ErrNotFound) {
		state, err = enroll(ctx, cfg, engineInfo)
		if err != nil {
			return fmt.Errorf("enroll: %w", err)
		}

		err = agentstate.Save(cfg.DataDir, state)
		if err != nil {
			return fmt.Errorf("save agent state: %w", err)
		}
	} else if err != nil {
		return fmt.Errorf("load agent state: %w", err)
	}

	hello := &wire.HelloPayload{
		Hostname:      engineInfo.Hostname,
		OS:            engineInfo.OS,
		Arch:          engineInfo.Arch,
		EngineVersion: engineInfo.EngineVersion,
		SwarmRole:     engineInfo.SwarmRole,
	}

	var snapshot *wire.InventorySnapshotPayload

	if engineInfo.SwarmRole == "manager" {
		nodeInfos, nodeErr := dockerCli.NodeList(ctx)
		if nodeErr != nil {
			log.Warn("node list unavailable", slog.String("err", nodeErr.Error()))
		} else {
			snapshot = buildSnapshot(nodeInfos)
		}
	}

	client := agent.New(cfg.Controller.URL, state.AgentID, state.Token, hello, snapshot)
	client.Run(ctx)

	return nil
}

type enrollRequestBody struct {
	BootstrapToken string `json:"bootstrapToken"`
	Hostname       string `json:"hostname"`
	OS             string `json:"os"`
	Arch           string `json:"arch"`
	EngineVersion  string `json:"engineVersion"`
	SwarmRole      string `json:"swarmRole"`
}

type enrollResponseBody struct {
	AgentID string `json:"agentId"`
	Token   string `json:"token"`
}

func enroll(
	ctx context.Context,
	cfg *config.AgentConfig,
	info *dockerclient.EngineInfo,
) (*agentstate.State, error) {
	reqBody := enrollRequestBody{
		BootstrapToken: cfg.Controller.BootstrapToken,
		Hostname:       info.Hostname,
		OS:             info.OS,
		Arch:           info.Arch,
		EngineVersion:  info.EngineVersion,
		SwarmRole:      info.SwarmRole,
	}

	bodyJSON, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("marshal enroll request: %w", err)
	}

	enrollURL := cfg.Controller.URL + "/api/agents/enroll"

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		enrollURL,
		bytes.NewReader(bodyJSON),
	)
	if err != nil {
		return nil, fmt.Errorf("create enroll request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("enroll request: %w", err)
	}

	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated {
		return nil, fmt.Errorf( //nolint:err113 // status code is dynamic
			unexpectedHTTPStatus,
			resp.StatusCode,
		)
	}

	var result enrollResponseBody

	err = json.NewDecoder(resp.Body).Decode(&result)
	if err != nil {
		return nil, fmt.Errorf("decode enroll response: %w", err)
	}

	logger.L().Info("enrolled with controller")

	return &agentstate.State{AgentID: result.AgentID, Token: result.Token}, nil
}

func buildSnapshot(nodeInfos []dockerclient.NodeInfo) *wire.InventorySnapshotPayload {
	records := make([]wire.NodeRecord, 0, len(nodeInfos))

	for idx := range nodeInfos {
		nodeInfo := &nodeInfos[idx]
		records = append(records, wire.NodeRecord{
			NodeID:        nodeInfo.NodeID,
			Hostname:      nodeInfo.Hostname,
			Role:          nodeInfo.Role,
			Availability:  nodeInfo.Availability,
			Status:        nodeInfo.Status,
			ManagerStatus: nodeInfo.ManagerStatus,
			EngineVersion: nodeInfo.EngineVersion,
			OS:            nodeInfo.OS,
			Arch:          nodeInfo.Arch,
			Addr:          nodeInfo.Addr,
			Labels:        nodeInfo.Labels,
			CPUCount:      nodeInfo.CPUCount,
			MemBytes:      nodeInfo.MemBytes,
		})
	}

	return &wire.InventorySnapshotPayload{Nodes: records}
}

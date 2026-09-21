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
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/leinardi/runhold/internal/agent/collector"
	"github.com/leinardi/runhold/internal/agent/composerefresh"
	"github.com/leinardi/runhold/internal/agent/composereport"
	"github.com/leinardi/runhold/internal/agent/dockerhealth"
	"github.com/leinardi/runhold/internal/agent/executor"
	"github.com/leinardi/runhold/internal/agent/logstream"
	"github.com/leinardi/runhold/internal/agent/termsession"
	"github.com/leinardi/runhold/internal/agentstate"
	"github.com/leinardi/runhold/internal/buildinfo"
	"github.com/leinardi/runhold/internal/composecli"
	"github.com/leinardi/runhold/internal/composeprobe"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/transport/agent"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const unexpectedHTTPStatus = "enroll: unexpected HTTP status %d"

var errNoPEMCerts = errors.New("no valid PEM certificates found")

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

	// The agent keeps its own recent output in memory, redacted exactly as stdout is, so the console
	// can show it without shell access to the host.
	logRing := logger.NewRing(logger.DefaultRingBytes)
	logger.ConfigureWithRing(cfg.Log.Format, cfg.Log.Level, cfg.Log.IncludeTime, logRing)

	log := logger.L()
	log.Info("runhold agent starting")

	dockerCli, err := dockerclient.New()
	if err != nil {
		return fmt.Errorf("connect docker: %w", err)
	}

	defer dockerCli.Close()

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	// Before enrollment and the collector, so a profile can be taken of them, and returning the
	// error so a refused address stops the process instead of leaving an operator profiling
	// nothing.
	err = startPprof(ctx)
	if err != nil {
		return err
	}

	// Probe the Docker daemon health without blocking startup.
	// If the daemon is unreachable we still enroll and connect to the controller
	// so the UI can surface a "degraded" banner. The probe retries automatically
	// and triggers callbacks when the daemon becomes available or goes away.
	probe := dockerhealth.New(dockerCli)

	engineInfo, dockerErr := dockerCli.Info(ctx)

	hello := buildHello(engineInfo, dockerErr)

	// Built once, up front, so enrollment (an HTTP call) and the WebSocket dial both honor the
	// same controller.tls settings -- a private/self-signed controller must be reachable at
	// enrollment time too, not just once an agent is already enrolled.
	tlsCfg, err := buildTLSConfig(cfg)
	if err != nil {
		return fmt.Errorf("build TLS config: %w", err)
	}

	state, err := agentstate.Load(cfg.DataDir)
	if errors.Is(err, agentstate.ErrNotFound) {
		state, err = enroll(ctx, cfg, engineInfo, tlsCfg)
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

	coll := collector.New(dockerCli, probe)
	exec := executor.New(dockerCli, coll.TriggerRefresh).
		WithComposeRefresh(composeRefresher(cfg, dockerCli).Handle)
	logMgr := logstream.New(dockerCli)
	termMgr := termsession.New(dockerCli)

	log.Info("starting agent",
		slog.String("agent_id", state.AgentID),
		slog.Bool("docker_available", engineInfo != nil),
	)

	// One builder for both Compose reports: capability, on every heartbeat, and the declared
	// project set, on its own slower cadence. They read the same configuration and run the same
	// probes, so building them from two objects would let the two answers describe different
	// configurations of the same agent.
	composeBuilder := composeReporter(cfg, dockerCli)

	// Volume sizing is the expensive part of a disk sample, so it has its own slower cadence.
	coll.SetVolumeInterval(cfg.Telemetry.VolumeInterval)

	agentClient := agent.New(
		cfg.Controller.URL,
		state.AgentID,
		state.Token,
		hello,
		probe,
		coll,
		exec,
		logMgr,
		termMgr,
		tlsCfg,
	).WithComposeCapability(composeBuilder.Build).
		WithComposeDeclarations(composeBuilder.Declarations).
		WithHeartbeatInterval(cfg.Controller.HeartbeatInterval).
		WithDiskTelemetry(coll.DiskUsage, cfg.Telemetry.DiskInterval).
		WithLogRing(logRing)

	// Run the health probe in the background for the lifetime of the agent.
	go probe.Run(ctx)

	agentClient.Run(ctx)

	return nil
}

// composeReporter builds the agent's Compose reporter: capability once per heartbeat, and the
// declared project set on its own cadence.
//
// The configuration is captured here, at startup, and never re-read: LoadAgent runs once, so an
// edited compose_projects takes effect on restart. What is re-evaluated every heartbeat is runtime
// capability against that captured config — whether the CLI is there, whether the files are still
// readable, whether the mounts prove path identity. The plugin is resolved and stamped every
// heartbeat and executed for its version only when the binary changes, and at least hourly. The
// agent's own mounts are read once per process: they are fixed when its container is created. Reporting on a config the process has not
// read would be reporting on something that is not running.
func composeReporter(
	cfg *config.AgentConfig,
	dockerCli *dockerclient.Client,
) *composereport.Builder {
	return composereport.New(&composereport.Options{
		Projects:        cfg.ComposeProjects,
		Run:             composeprobe.ExecRunner,
		Root:            "/",
		DockerConfigDir: dockerConfigDir(),
		// The endpoint this agent's own client resolved. A refresh pins its child process to it, so
		// an endpoint no child can be pinned to is reported as a capability answer rather than
		// discovered after a dispatch that then fails.
		DockerHost: dockerCli.DaemonHost(),
		Mounts:     composereport.MountLookup(agentMounts(dockerCli)),
	})
}

// composeRefresher builds the agent's dispatched-refresh entry point.
//
// It reads the same configuration the capability reporter does, and deliberately so: capability is
// the promise and this is what keeps it. An agent that advertised a project as refreshable and then
// ran against a different configuration would be reporting on something it does not do.
func composeRefresher(
	cfg *config.AgentConfig,
	dockerCli *dockerclient.Client,
) *composerefresh.Refresher {
	return composerefresh.New(&composerefresh.Options{
		Projects:        cfg.ComposeProjects,
		Run:             composeprobe.ExecRunner,
		Root:            "/",
		DockerConfigDir: dockerConfigDir(),
		DockerHost:      dockerCli.DaemonHost(),
		Mounts:          agentMounts(dockerCli),
		Node: &composecli.Node{
			Observe: func(ctx context.Context) (*composecli.Facts, error) {
				return observeEngine(ctx, dockerCli)
			},
			Health: func(ctx context.Context, containerID string) (composecli.Health, error) {
				health, err := dockerCli.InspectContainerHealth(ctx, containerID)
				if err != nil {
					return composecli.Health{}, fmt.Errorf("inspect container health: %w", err)
				}

				return composecli.Health{
					Configured: health.Configured,
					Status:     health.Status,
					Running:    health.Running,
				}, nil
			},
		},
	})
}

// observeEngine is one look at this node: the containers, networks and volumes a refresh is judged
// against, all read at the same moment so two checks cannot disagree about the world.
func observeEngine(
	ctx context.Context,
	dockerCli *dockerclient.Client,
) (*composecli.Facts, error) {
	containers, err := dockerCli.ListContainers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}

	networks, err := dockerCli.ListNetworks(ctx)
	if err != nil {
		return nil, fmt.Errorf("list networks: %w", err)
	}

	volumes, err := dockerCli.ListVolumes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list volumes: %w", err)
	}

	return &composecli.Facts{Containers: containers, Networks: networks, Volumes: volumes}, nil
}

// agentMounts reads the agent's own container mounts, for the path-identity proof.
func agentMounts(dockerCli *dockerclient.Client) composeprobe.MountLookup {
	return func(ctx context.Context, containerID string) ([]composeprobe.Mount, error) {
		found, err := dockerCli.ContainerMounts(ctx, containerID)
		if err != nil {
			return nil, fmt.Errorf("inspect own container: %w", err)
		}

		mounts := make([]composeprobe.Mount, 0, len(found))
		for idx := range found {
			mounts = append(mounts, composeprobe.Mount{
				Type:        found[idx].Type,
				Source:      found[idx].Source,
				Destination: found[idx].Destination,
			})
		}

		return mounts, nil
	}
}

// dockerConfigDir resolves the operator's Docker config directory the same way the Docker CLI does.
//
// The directory, not the file: it is both what is read — for which registry hosts the agent holds
// an inline credential — and what a Compose invocation is handed as DOCKER_CONFIG, so the operator's
// credentials stay in the one place the operator put them and are never copied to a second file.
// The file's contents are never logged, reported, or persisted.
func dockerConfigDir() string {
	dir := os.Getenv("DOCKER_CONFIG")
	if dir != "" {
		return dir
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}

	return filepath.Join(home, ".docker")
}

// buildHello constructs the initial hello payload from engine info.
// When engineInfo is nil (daemon unreachable), placeholder values are used
// and DockerAvailable is set to false.
func buildHello(info *dockerclient.EngineInfo, dockerErr error) *wire.HelloPayload {
	hello := &wire.HelloPayload{
		DockerAvailable: info != nil,
		SwarmRole:       "none",
		// Said, not inferred: it is what lets the controller tell "this agent will never report
		// Compose capability" from "it has not reported yet".
		ProtocolVersion: wire.ProtocolVersion,
		// The build, so the console can show which one runs on this host and mark it when it
		// differs from the controller's.
		Version: buildinfo.Version(),
	}

	if info != nil {
		hello.Hostname = info.Hostname
		hello.OS = info.OS
		hello.Arch = info.Arch
		hello.EngineVersion = info.EngineVersion
		hello.SwarmRole = info.SwarmRole
		hello.SelfNodeID = info.SwarmNodeID
	} else {
		hostname, _ := os.Hostname()
		hello.Hostname = hostname

		if dockerErr != nil {
			hello.DockerError = dockerErr.Error()
		}
	}

	return hello
}

// enrollRequestBody is the enrollment body. The bootstrap token is not in it: it is sent as the
// bearer token.
type enrollRequestBody struct {
	Hostname      string `json:"hostname"`
	OS            string `json:"os"`
	Arch          string `json:"arch"`
	EngineVersion string `json:"engineVersion"`
	SwarmRole     string `json:"swarmRole"`
}

type enrollResponseBody struct {
	AgentID    string `json:"agentId"`
	AgentToken string `json:"agentToken"`
}

func enroll(
	ctx context.Context,
	cfg *config.AgentConfig,
	info *dockerclient.EngineInfo,
	tlsCfg *tls.Config,
) (*agentstate.State, error) {
	reqBody := enrollRequestBody{SwarmRole: "none"}

	if info != nil {
		reqBody.Hostname = info.Hostname
		reqBody.OS = info.OS
		reqBody.Arch = info.Arch
		reqBody.EngineVersion = info.EngineVersion
		reqBody.SwarmRole = info.SwarmRole
	} else {
		hostname, _ := os.Hostname()
		reqBody.Hostname = hostname
	}

	bodyJSON, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("marshal enroll request: %w", err)
	}

	httpBase := strings.NewReplacer("ws://", "http://", "wss://", "https://").
		Replace(cfg.Controller.URL)
	enrollURL := httpBase + "/api/agents/enroll"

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
	req.Header.Set("Authorization", "Bearer "+cfg.Controller.BootstrapToken)

	// Reuse the same controller.tls settings the WebSocket dial uses (buildTLSConfig), not
	// http.DefaultClient -- otherwise a controller.tls.ca_file/skip_verify config that lets the
	// agent trust the controller's private/self-signed cert only ever applies after enrollment,
	// and a fresh agent's enroll request fails cert verification against the same controller.
	httpClient := &http.Client{Transport: &http.Transport{TLSClientConfig: tlsCfg}}

	resp, err := httpClient.Do(req)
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

	return &agentstate.State{AgentID: result.AgentID, Token: result.AgentToken}, nil
}

func buildTLSConfig(cfg *config.AgentConfig) (*tls.Config, error) {
	tlsCfg := &tls.Config{
		InsecureSkipVerify: cfg.Controller.TLS.SkipVerify, //nolint:gosec // user-controlled opt-in
	}

	if cfg.Controller.TLS.CAFile != "" {
		pem, err := os.ReadFile(cfg.Controller.TLS.CAFile)
		if err != nil {
			return nil, fmt.Errorf("read TLS CA file %q: %w", cfg.Controller.TLS.CAFile, err)
		}

		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("TLS CA file %q: %w", cfg.Controller.TLS.CAFile, errNoPEMCerts)
		}

		tlsCfg.RootCAs = pool
	}

	if cfg.Controller.TLS.SkipVerify && cfg.Controller.TLS.CAFile != "" {
		logger.L().
			Warn("controller.tls.skip_verify is true but ca_file is also set; ca_file takes precedence — skip_verify ignored")

		tlsCfg.InsecureSkipVerify = false
	}

	return tlsCfg, nil
}

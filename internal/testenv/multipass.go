//go:build integration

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

package testenv

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"text/template"
	"time"

	"github.com/docker/docker/api/types/swarm"
	dockerclient "github.com/docker/docker/client"
	"golang.org/x/sync/errgroup"
)

//go:embed template/cloud-init.yaml.tmpl
var cloudInitTmpl string

const (
	defaultVMCPUs   = "2"
	defaultVMMemory = "2G"
	defaultVMDisk   = "10G"
	defaultVMImage  = "24.04"
	ipWaitDuration  = 90 * time.Second
	vmReadyWait     = 5 * time.Minute
	envVMCPUs       = "RUNHOLD_TEST_VM_CPUS"
	envVMMemory     = "RUNHOLD_TEST_VM_MEMORY"
	envVMDisk       = "RUNHOLD_TEST_VM_DISK"
	envVMImage      = "RUNHOLD_TEST_VM_IMAGE"
	// pollInterval is deliberately slow: every poll here shells out to a VM.
	pollInterval = 2 * time.Second
)

// multipassVMNode holds per-VM metadata during Up.
type multipassVMNode struct {
	name string
	role NodeRole
	vmIP string
}

// MultipassProvider provisions a multi-node Docker Swarm cluster using real
// Ubuntu VMs managed by the multipass CLI. Requires multipass to be installed.
type MultipassProvider struct {
	vmCPUs   string
	vmMemory string
	vmDisk   string
	vmImage  string
}

// NewMultipassProvider creates a MultipassProvider, verifying that the
// multipass binary is available in PATH.
func NewMultipassProvider() (*MultipassProvider, error) {
	_, err := exec.LookPath("multipass")
	if err != nil {
		return nil, fmt.Errorf(
			"multipass not found in PATH — install from https://multipass.run: %w",
			err,
		)
	}

	prov := &MultipassProvider{
		vmCPUs:   envOrDefault(envVMCPUs, defaultVMCPUs),
		vmMemory: envOrDefault(envVMMemory, defaultVMMemory),
		vmDisk:   envOrDefault(envVMDisk, defaultVMDisk),
		vmImage:  envOrDefault(envVMImage, defaultVMImage),
	}

	return prov, nil
}

func envOrDefault(key, def string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}

	return def
}

// Name implements Provider.
func (*MultipassProvider) Name() string { return providerMultipass }

// Up implements Provider.
//
//nolint:gocritic // hugeParam: the Spec value copy is deliberate and the signature is fixed by Provider.
func (p *MultipassProvider) Up(ctx context.Context, spec Spec) (_ *Cluster, retErr error) {
	p.normalizeSpec(&spec)
	log := spec.Logger

	//nolint:contextcheck // the deferred cleanup uses context.Background() on purpose: it has to
	// run after ctx is canceled.
	defer func() {
		if retErr != nil && !spec.KeepOnFailure {
			p.cleanup(context.Background(), spec.EnvID, log)
		}
	}()

	cloudInitFile, err := p.renderCloudInit(spec.EnvID)
	if err != nil {
		return nil, err
	}
	defer os.Remove(cloudInitFile)

	log.Info("provisioning VMs", slog.String("envid", spec.EnvID))

	nodes, err := p.provisionVMs(ctx, &spec, cloudInitFile)
	if err != nil {
		return nil, err
	}

	log.Info("all VM Docker daemons ready", slog.Int("count", len(nodes)))

	tokens, err := p.initSwarmOnVMs(ctx, nodes[0])
	if err != nil {
		return nil, err
	}

	log.Info("swarm initialized on manager", slog.String("node", nodes[0].name))

	workers := nodes[1:]

	err = p.joinVMWorkers(ctx, nodes[0].vmIP, workers, tokens.Worker)
	if err != nil {
		return nil, err
	}

	log.Info("VM workers joined swarm")

	totalNodes := spec.Managers + spec.Workers

	err = p.waitForVMSwarmReady(ctx, nodes[0], totalNodes)
	if err != nil {
		return nil, err
	}

	log.Info("all swarm nodes ready")

	return p.buildVMCluster(&spec, nodes, tokens), nil
}

// Down implements Provider.
func (p *MultipassProvider) Down(ctx context.Context, cluster *Cluster) error {
	if cluster == nil {
		return nil
	}

	p.cleanup(ctx, cluster.Spec.EnvID, cluster.Spec.Logger)

	return nil
}

// Sweep deletes all Multipass VMs whose names start with "runhold-it-".
// It is intended for manual cleanup; the DinD sweeper handles age-based GC
// automatically, but Multipass does not expose creation timestamps.
func (p *MultipassProvider) Sweep(ctx context.Context, log *slog.Logger) {
	prefix := "runhold-it-"

	names, err := p.listVMsByPrefix(ctx, prefix)
	if err != nil {
		log.Warn("sweep: list VMs", slog.String("err", err.Error()))

		return
	}

	for _, name := range names {
		log.Info("sweep: deleting VM", slog.String("name", name))

		runErr := p.runMultipass(ctx, "delete", "--purge", name)
		if runErr != nil {
			log.Warn(
				"sweep: delete VM",
				slog.String("name", name),
				slog.String("err", runErr.Error()),
			)
		}
	}
}

// --- internal helpers ---

// normalizeSpec fills in the defaults on the Spec it is given, in place.
func (*MultipassProvider) normalizeSpec(spec *Spec) {
	if spec.OverlayNetwork == "" {
		spec.OverlayNetwork = defaultOverlayNetwork
	}

	if spec.Logger == nil {
		spec.Logger = NewLogger()
	}
}

func (*MultipassProvider) renderCloudInit(envID string) (string, error) {
	tmpl, err := template.New("cloud-init").Parse(cloudInitTmpl)
	if err != nil {
		return "", fmt.Errorf("parse cloud-init template: %w", err)
	}

	var buf bytes.Buffer

	err = tmpl.Execute(&buf, struct{ EnvID string }{EnvID: envID})
	if err != nil {
		return "", fmt.Errorf("render cloud-init template: %w", err)
	}

	tmpFile, err := os.CreateTemp("", "runhold-cloud-init-*.yaml")
	if err != nil {
		return "", fmt.Errorf("create cloud-init temp file: %w", err)
	}
	defer tmpFile.Close()

	_, err = tmpFile.Write(buf.Bytes())
	if err != nil {
		return "", fmt.Errorf("write cloud-init temp file: %w", err)
	}

	return tmpFile.Name(), nil
}

func (p *MultipassProvider) provisionVMs(
	ctx context.Context,
	spec *Spec,
	cloudInitFile string,
) ([]*multipassVMNode, error) {
	total := spec.Managers + spec.Workers
	nodes := make([]*multipassVMNode, total)

	grp, gCtx := errgroup.WithContext(ctx)

	for idx := range spec.Managers {
		vmName := ResourceName(spec.EnvID, fmt.Sprintf("manager-%d", idx))
		nodeIdx := idx

		grp.Go(func() error {
			node, err := p.launchVM(gCtx, spec, vmName, cloudInitFile, RoleManager)
			if err != nil {
				return err
			}

			nodes[nodeIdx] = node

			return nil
		})
	}

	for idx := range spec.Workers {
		vmName := ResourceName(spec.EnvID, fmt.Sprintf("worker-%d", idx))
		nodeIdx := spec.Managers + idx

		grp.Go(func() error {
			node, err := p.launchVM(gCtx, spec, vmName, cloudInitFile, RoleWorker)
			if err != nil {
				return err
			}

			nodes[nodeIdx] = node

			return nil
		})
	}

	err := grp.Wait()
	if err != nil {
		return nil, fmt.Errorf("launch VMs: %w", err)
	}

	return nodes, nil
}

func (p *MultipassProvider) launchVM(
	ctx context.Context,
	spec *Spec,
	name, cloudInitFile string,
	role NodeRole,
) (*multipassVMNode, error) {
	err := p.runMultipass(ctx,
		"launch",
		"--name", name,
		"--cpus", p.vmCPUs,
		"--memory", p.vmMemory,
		"--disk", p.vmDisk,
		"--cloud-init", cloudInitFile,
		p.vmImage,
	)
	if err != nil {
		return nil, fmt.Errorf("launch VM %q: %w", name, err)
	}

	vmIP, err := p.waitForVMIP(ctx, name)
	if err != nil {
		return nil, err
	}

	spec.Logger.Debug("VM IP assigned", slog.String("name", name), slog.String("ip", vmIP))

	err = waitForDockerDaemon(ctx, vmIP, vmReadyWait)
	if err != nil {
		return nil, fmt.Errorf("VM %q Docker daemon: %w", name, err)
	}

	spec.Logger.Debug("VM Docker daemon ready", slog.String("name", name))

	return &multipassVMNode{name: name, role: role, vmIP: vmIP}, nil
}

func (p *MultipassProvider) waitForVMIP(ctx context.Context, name string) (string, error) {
	deadline := time.Now().Add(ipWaitDuration)

	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		vmIP, err := p.queryVMIP(ctx, name)
		if err == nil && vmIP != "" {
			return vmIP, nil
		}

		if time.Now().After(deadline) {
			return "", fmt.Errorf(
				"VM %q did not get an IP within %s: %w",
				name,
				ipWaitDuration,
				errNoVMIP,
			)
		}

		select {
		case <-ctx.Done():
			return "", fmt.Errorf("wait for VM IP %q: %w", name, ctx.Err())
		case <-ticker.C:
		}
	}
}

// multipassInfoOutput is a partial unmarshalling target for `multipass info --format json`.
type multipassInfoOutput struct {
	Info map[string]struct {
		IPv4 []string `json:"ipv4"`
	} `json:"info"`
}

func (p *MultipassProvider) queryVMIP(ctx context.Context, name string) (string, error) {
	out, err := p.outputMultipass(ctx, "info", "--format", "json", name)
	if err != nil {
		return "", err
	}

	var parsed multipassInfoOutput

	err = json.Unmarshal(out, &parsed)
	if err != nil {
		return "", fmt.Errorf("parse multipass info output: %w", err)
	}

	vmData, ok := parsed.Info[name]
	if !ok || len(vmData.IPv4) == 0 {
		return "", nil
	}

	return vmData.IPv4[0], nil
}

// multipassListOutput is a partial unmarshalling target for `multipass list --format json`.
type multipassListOutput struct {
	List []struct {
		Name string `json:"name"`
	} `json:"list"`
}

func (p *MultipassProvider) listVMsByPrefix(ctx context.Context, prefix string) ([]string, error) {
	out, err := p.outputMultipass(ctx, "list", "--format", "json")
	if err != nil {
		return nil, err
	}

	var parsed multipassListOutput

	err = json.Unmarshal(out, &parsed)
	if err != nil {
		return nil, fmt.Errorf("parse multipass list output: %w", err)
	}

	var names []string

	for _, vm := range parsed.List {
		if strings.HasPrefix(vm.Name, prefix) {
			names = append(names, vm.Name)
		}
	}

	return names, nil
}

func waitForDockerDaemon(ctx context.Context, vmIP string, timeout time.Duration) error {
	cli, err := dockerclient.NewClientWithOpts(
		dockerclient.WithHost("tcp://"+vmIP+":2375"),
		dockerclient.WithAPIVersionNegotiation(),
	)
	if err != nil {
		return fmt.Errorf("create Docker client for %s: %w", vmIP, err)
	}
	defer cli.Close()

	deadline := time.Now().Add(timeout)

	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		_, pingErr := cli.Ping(ctx)
		if pingErr == nil {
			return nil
		}

		if time.Now().After(deadline) {
			return fmt.Errorf("docker daemon at %s not ready after %s: %w", vmIP, timeout, pingErr)
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for Docker daemon %s: %w", vmIP, ctx.Err())
		case <-ticker.C:
		}
	}
}

func (*MultipassProvider) initSwarmOnVMs(
	ctx context.Context,
	manager *multipassVMNode,
) (swarm.JoinTokens, error) {
	cli, err := dockerclient.NewClientWithOpts(
		dockerclient.WithHost("tcp://"+manager.vmIP+":2375"),
		dockerclient.WithAPIVersionNegotiation(),
	)
	if err != nil {
		return swarm.JoinTokens{}, fmt.Errorf("connect to manager %q: %w", manager.name, err)
	}
	defer cli.Close()

	_, err = cli.SwarmInit(ctx, swarm.InitRequest{
		ListenAddr:    "0.0.0.0:" + swarmManagePort,
		AdvertiseAddr: manager.vmIP,
	})
	if err != nil {
		return swarm.JoinTokens{}, fmt.Errorf("swarm init on %q: %w", manager.name, err)
	}

	info, err := cli.SwarmInspect(ctx)
	if err != nil {
		return swarm.JoinTokens{}, fmt.Errorf("swarm inspect on %q: %w", manager.name, err)
	}

	return info.JoinTokens, nil
}

func (*MultipassProvider) joinVMWorkers(
	ctx context.Context,
	managerIP string,
	workers []*multipassVMNode,
	workerToken string,
) error {
	remoteAddr := managerIP + ":" + swarmManagePort

	for _, worker := range workers {
		cli, err := dockerclient.NewClientWithOpts(
			dockerclient.WithHost("tcp://"+worker.vmIP+":2375"),
			dockerclient.WithAPIVersionNegotiation(),
		)
		if err != nil {
			return fmt.Errorf("connect to worker %q: %w", worker.name, err)
		}

		err = cli.SwarmJoin(ctx, swarm.JoinRequest{
			ListenAddr:  "0.0.0.0:" + swarmManagePort,
			RemoteAddrs: []string{remoteAddr},
			JoinToken:   workerToken,
		})
		cli.Close()

		if err != nil {
			return fmt.Errorf("swarm join on worker %q: %w", worker.name, err)
		}
	}

	return nil
}

func (*MultipassProvider) waitForVMSwarmReady(
	ctx context.Context,
	manager *multipassVMNode,
	totalNodes int,
) error {
	cli, err := dockerclient.NewClientWithOpts(
		dockerclient.WithHost("tcp://"+manager.vmIP+":2375"),
		dockerclient.WithAPIVersionNegotiation(),
	)
	if err != nil {
		return fmt.Errorf("connect to manager %q: %w", manager.name, err)
	}
	defer cli.Close()

	deadline := time.Now().Add(swarmReadyWait)

	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		nodes, listErr := cli.NodeList(ctx, swarm.NodeListOptions{})
		if listErr == nil {
			ready := 0

			for idx := range nodes {
				if nodes[idx].Status.State == swarm.NodeStateReady {
					ready++
				}
			}

			if ready == totalNodes {
				return nil
			}
		}

		if time.Now().After(deadline) {
			return fmt.Errorf(
				"VM swarm did not reach %d ready nodes within %s: %w",
				totalNodes,
				swarmReadyWait,
				errSwarmNotReady,
			)
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for VM swarm ready: %w", ctx.Err())
		case <-ticker.C:
		}
	}
}

func (*MultipassProvider) buildVMCluster(
	spec *Spec,
	nodes []*multipassVMNode,
	tokens swarm.JoinTokens,
) *Cluster {
	clusterNodes := make([]Node, len(nodes))
	for idx, node := range nodes {
		clusterNodes[idx] = Node{
			Name:       node.name,
			Role:       node.role,
			Addr:       node.vmIP,
			DockerHost: "tcp://" + node.vmIP + ":2375",
		}
	}

	return &Cluster{
		Spec:    *spec,
		Nodes:   clusterNodes,
		Manager: clusterNodes[0],
		JoinTokens: JoinTokens{
			Manager: tokens.Manager,
			Worker:  tokens.Worker,
		},
	}
}

func (p *MultipassProvider) cleanup(ctx context.Context, envID string, log *slog.Logger) {
	prefix := "runhold-it-" + envID + "-"

	names, err := p.listVMsByPrefix(ctx, prefix)
	if err != nil {
		log.Warn("cleanup: list VMs", slog.String("envid", envID), slog.String("err", err.Error()))

		return
	}

	for _, name := range names {
		delErr := p.runMultipass(ctx, "delete", "--purge", name)
		if delErr != nil {
			log.Warn(
				"cleanup: delete VM",
				slog.String("name", name),
				slog.String("err", delErr.Error()),
			)
		}
	}
}

func (*MultipassProvider) runMultipass(ctx context.Context, args ...string) error {
	cmd := exec.CommandContext(ctx, "multipass", args...)
	cmd.Stderr = os.Stderr

	err := cmd.Run()
	if err != nil {
		return fmt.Errorf("multipass %s: %w", strings.Join(args, " "), err)
	}

	return nil
}

func (*MultipassProvider) outputMultipass(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "multipass", args...)

	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("multipass %s: %w", strings.Join(args, " "), err)
	}

	return out, nil
}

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
	"context"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/swarm"
	dockerclient "github.com/moby/moby/client"
)

const (
	defaultDinDImage = "docker:27.5-dind"
	envDinDImage     = "RUNHOLD_TEST_DIND_IMAGE"
	dindDaemonPort   = "2375/tcp"
	swarmManagePort  = "2377"
	daemonReadyWait  = 30 * time.Second
	swarmReadyWait   = 60 * time.Second
	// dindPollInterval is how often readiness is re-checked: the daemons are local containers, so
	// polling them is cheap and a tighter interval takes seconds off every suite bring-up. The
	// Multipass provider polls far more slowly (see pollInterval there), because each of its polls
	// shells out to a VM.
	dindPollInterval = 500 * time.Millisecond
)

// dindNode holds per-node metadata collected during Up.
type dindNode struct {
	name        string
	containerID string
	role        NodeRole
	bridgeIP    string // IP on the user-defined bridge — used for swarm advertise-addr
	hostPort    int    // random host port mapped to container port 2375
}

// DinDProvider provisions a multi-node Docker Swarm cluster using privileged
// docker:dind containers connected via a shared user-defined bridge network.
// It requires a running Docker daemon on the host.
type DinDProvider struct {
	hostClient *dockerclient.Client
	dindImage  string
}

// NewDinDProvider creates a DinDProvider connected to the host Docker daemon.
func NewDinDProvider() (*DinDProvider, error) {
	cli, err := dockerclient.New(dockerclient.FromEnv)
	if err != nil {
		return nil, fmt.Errorf("connect to host Docker daemon: %w", err)
	}

	img := os.Getenv(envDinDImage)
	if img == "" {
		img = defaultDinDImage
	}

	return &DinDProvider{hostClient: cli, dindImage: img}, nil
}

// Name implements Provider.
func (*DinDProvider) Name() string { return providerDinD }

// Up implements Provider. It creates a bridge network, provisions DinD
// containers, initializes a Swarm cluster, and returns a ready Cluster.
// On failure (and KeepOnFailure == false) all allocated resources are removed.
//
//nolint:gocritic // hugeParam: the Spec value copy is deliberate and the signature is fixed by Provider.
func (p *DinDProvider) Up(ctx context.Context, spec Spec) (_ *Cluster, retErr error) {
	p.normalizeSpec(&spec)
	log := spec.Logger

	//nolint:contextcheck // the deferred cleanup uses context.Background() on purpose: it has to
	// run after ctx is canceled.
	defer func() {
		if retErr != nil && !spec.KeepOnFailure {
			p.cleanup(context.Background(), spec.EnvID, log)
		}
	}()

	// Fail closed before anything is created: a typo in the stale-after window must not shorten it.
	rules, err := DefaultRules(spec.EnvID)
	if err != nil {
		return nil, err
	}

	owner, err := CurrentOwner()
	if err != nil {
		return nil, err
	}

	labels := envLabels(&spec, owner, rules.Now)

	// Best-effort GC of the environments earlier runs leaked when they panicked or were killed.
	p.Sweep(ctx, rules, log)

	networkName := ResourceName(spec.EnvID, "net")

	err = p.ensureImage(ctx, p.dindImage, log)
	if err != nil {
		return nil, err
	}

	netID, err := p.createBridgeNetwork(ctx, networkName, labels)
	if err != nil {
		return nil, err
	}

	log.Info(
		"bridge network created",
		slog.String("network", networkName),
		slog.String("id", netID),
	)

	nodes, err := p.provisionNodes(ctx, &spec, networkName, labels)
	if err != nil {
		return nil, err
	}

	log.Info("DinD containers started", slog.Int("count", len(nodes)))

	err = p.waitForDaemons(ctx, nodes, log)
	if err != nil {
		return nil, err
	}

	log.Info("inner daemons ready")

	tokens, err := p.initSwarm(ctx, nodes[0])
	if err != nil {
		return nil, err
	}

	log.Info("swarm initialized on manager", slog.String("node", nodes[0].name))

	workers := nodes[1:]

	err = p.joinWorkers(ctx, nodes[0].bridgeIP, workers, tokens.Worker)
	if err != nil {
		return nil, err
	}

	log.Info("workers joined swarm")

	totalNodes := spec.Managers + spec.Workers

	err = p.waitForSwarmReady(ctx, nodes[0], totalNodes)
	if err != nil {
		return nil, err
	}

	log.Info("all swarm nodes ready")

	return p.buildCluster(&spec, nodes, tokens), nil
}

// Down implements Provider. It removes all containers and networks
// associated with the cluster's envID.
func (p *DinDProvider) Down(ctx context.Context, cluster *Cluster) error {
	if cluster == nil {
		return nil
	}

	p.cleanup(ctx, cluster.Spec.EnvID, cluster.Spec.Logger)

	return nil
}

// Sweep removes the DinD containers and networks of every other environment the rules find
// abandoned: stale, not kept, and owned by a process on this host that no longer exists (see
// SweepRules). Age alone is not enough, because a concurrent suite on the same daemon can be old
// too. It is called at the start of Up, and logs what it kept and why.
func (p *DinDProvider) Sweep(ctx context.Context, rules SweepRules, log *slog.Logger) {
	envs, err := p.listEnvs(ctx)
	if err != nil {
		log.Warn("sweep: list environments", slog.String("err", err.Error()))

		return
	}

	for _, env := range envs {
		verdict := rules.Decide(env)
		if !verdict.Remove {
			log.Debug(
				"sweep: keeping env",
				slog.String("envid", env.ID),
				slog.String("reason", verdict.Reason),
			)

			continue
		}

		log.Info(
			"sweep: cleaning leaked env",
			slog.String("envid", env.ID),
			slog.String("reason", verdict.Reason),
		)
		p.cleanup(ctx, env.ID, log)
	}
}

// listEnvs finds every environment with a container or a network on the host daemon, from their
// labels. A network can outlive its containers, so both are read.
func (p *DinDProvider) listEnvs(ctx context.Context) ([]Found, error) {
	args := make(dockerclient.Filters).Add("label", LabelEnvID)

	containers, err := p.hostClient.ContainerList(
		ctx,
		dockerclient.ContainerListOptions{All: true, Filters: args},
	)
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}

	nets, err := p.hostClient.NetworkList(ctx, dockerclient.NetworkListOptions{Filters: args})
	if err != nil {
		return nil, fmt.Errorf("list networks: %w", err)
	}

	byID := map[string]*Found{}
	add := func(labels map[string]string) {
		envID := labels[LabelEnvID]
		if envID == "" {
			return
		}

		found, ok := byID[envID]
		if !ok {
			found = &Found{ID: envID, Owner: labels[LabelOwner], Started: labels[LabelStarted]}
			byID[envID] = found
		}

		found.Keep = found.Keep || labels[LabelKeep] == labelTrue
	}

	for idx := range containers.Items {
		add(containers.Items[idx].Labels)
	}

	for idx := range nets.Items {
		add(nets.Items[idx].Labels)
	}

	envs := make([]Found, 0, len(byID))
	for _, found := range byID {
		envs = append(envs, *found)
	}

	slices.SortFunc(envs, func(a, b Found) int { return strings.Compare(a.ID, b.ID) })

	return envs, nil
}

// envLabels returns the labels every resource of an environment carries: its envid, the process
// that owns it and when it came up, which the sweep reads, and the keep label for a KeepOnFailure
// run, whose resources a failure leaves behind on purpose.
func envLabels(spec *Spec, owner Owner, started time.Time) map[string]string {
	labels := map[string]string{
		LabelEnvID:   spec.EnvID,
		LabelOwner:   owner.String(),
		LabelStarted: started.UTC().Truncate(time.Second).Format(time.RFC3339),
	}

	if spec.KeepOnFailure {
		labels[LabelKeep] = labelTrue
	}

	return labels
}

// --- internal helpers ---

// normalizeSpec fills in the defaults on the Spec it is given, in place.
func (*DinDProvider) normalizeSpec(spec *Spec) {
	if spec.OverlayNetwork == "" {
		spec.OverlayNetwork = defaultOverlayNetwork
	}

	if spec.Logger == nil {
		spec.Logger = NewLogger()
	}
}

func (p *DinDProvider) createBridgeNetwork(
	ctx context.Context,
	name string,
	labels map[string]string,
) (string, error) {
	resp, err := p.hostClient.NetworkCreate(ctx, name, dockerclient.NetworkCreateOptions{
		Driver: "bridge",
		Labels: labels,
	})
	if err != nil {
		return "", fmt.Errorf("create bridge network %q: %w", name, err)
	}

	return resp.ID, nil
}

func (p *DinDProvider) provisionNodes(
	ctx context.Context,
	spec *Spec,
	networkName string,
	labels map[string]string,
) ([]*dindNode, error) {
	total := spec.Managers + spec.Workers
	nodes := make([]*dindNode, 0, total)

	for idx := range spec.Managers {
		nodeName := ResourceName(spec.EnvID, fmt.Sprintf("manager-%d", idx))

		node, err := p.startOneNode(ctx, labels, networkName, nodeName, RoleManager)
		if err != nil {
			return nil, fmt.Errorf("start manager-%d: %w", idx, err)
		}

		nodes = append(nodes, node)
	}

	for idx := range spec.Workers {
		nodeName := ResourceName(spec.EnvID, fmt.Sprintf("worker-%d", idx))

		node, err := p.startOneNode(ctx, labels, networkName, nodeName, RoleWorker)
		if err != nil {
			return nil, fmt.Errorf("start worker-%d: %w", idx, err)
		}

		nodes = append(nodes, node)
	}

	return nodes, nil
}

func (p *DinDProvider) startOneNode(
	ctx context.Context,
	labels map[string]string,
	networkName, name string,
	role NodeRole,
) (*dindNode, error) {
	portSpec := network.MustParsePort(dindDaemonPort)
	cfg := &container.Config{
		Image:        p.dindImage,
		Env:          []string{"DOCKER_TLS_CERTDIR="},
		Labels:       labels,
		ExposedPorts: network.PortSet{portSpec: struct{}{}},
	}
	hostCfg := &container.HostConfig{
		Privileged: true,
		PortBindings: network.PortMap{
			portSpec: []network.PortBinding{
				{HostIP: netip.AddrFrom4([4]byte{127, 0, 0, 1}), HostPort: "0"},
			},
		},
	}
	netCfg := &network.NetworkingConfig{
		EndpointsConfig: map[string]*network.EndpointSettings{
			networkName: {},
		},
	}

	resp, err := p.hostClient.ContainerCreate(ctx, dockerclient.ContainerCreateOptions{
		Config:           cfg,
		HostConfig:       hostCfg,
		NetworkingConfig: netCfg,
		Name:             name,
	})
	if err != nil {
		return nil, fmt.Errorf("create container %q: %w", name, err)
	}

	_, err = p.hostClient.ContainerStart(ctx, resp.ID, dockerclient.ContainerStartOptions{})
	if err != nil {
		return nil, fmt.Errorf("start container %q: %w", name, err)
	}

	return p.inspectNode(ctx, resp.ID, name, role, networkName)
}

func (p *DinDProvider) inspectNode(
	ctx context.Context,
	containerID, name string,
	role NodeRole,
	networkName string,
) (*dindNode, error) {
	inspected, err := p.hostClient.ContainerInspect(
		ctx,
		containerID,
		dockerclient.ContainerInspectOptions{},
	)
	if err != nil {
		return nil, fmt.Errorf("inspect container %q: %w", name, err)
	}

	info := &inspected.Container

	netEndpoint, ok := info.NetworkSettings.Networks[networkName]
	if !ok || !netEndpoint.IPAddress.IsValid() {
		return nil, fmt.Errorf(
			"container %q has no address on network %q: %w",
			name,
			networkName,
			errNotAttached,
		)
	}

	portBindings := info.NetworkSettings.Ports[network.MustParsePort(dindDaemonPort)]
	if len(portBindings) == 0 {
		return nil, fmt.Errorf(
			"container %q: no host port binding for %s: %w",
			name,
			dindDaemonPort,
			errNoHostPort,
		)
	}

	hostPort, err := strconv.Atoi(portBindings[0].HostPort)
	if err != nil {
		return nil, fmt.Errorf(
			"container %q: parse host port %q: %w",
			name,
			portBindings[0].HostPort,
			err,
		)
	}

	return &dindNode{
		name:        name,
		containerID: containerID,
		role:        role,
		bridgeIP:    netEndpoint.IPAddress.String(),
		hostPort:    hostPort,
	}, nil
}

func newInnerClient(hostPort int) (*dockerclient.Client, error) {
	cli, err := dockerclient.New(
		dockerclient.WithHost(fmt.Sprintf("tcp://127.0.0.1:%d", hostPort)),
	)
	if err != nil {
		return nil, fmt.Errorf("create inner Docker client on port %d: %w", hostPort, err)
	}

	return cli, nil
}

func (p *DinDProvider) waitForDaemons(
	ctx context.Context,
	nodes []*dindNode,
	log *slog.Logger,
) error {
	for _, node := range nodes {
		err := p.waitForOneDaemon(ctx, node, log)
		if err != nil {
			return err
		}
	}

	return nil
}

func (*DinDProvider) waitForOneDaemon(
	ctx context.Context,
	node *dindNode,
	log *slog.Logger,
) error {
	cli, err := newInnerClient(node.hostPort)
	if err != nil {
		return err
	}
	defer cli.Close()

	deadline := time.Now().Add(daemonReadyWait)

	ticker := time.NewTicker(dindPollInterval)
	defer ticker.Stop()

	for {
		_, pingErr := cli.Ping(ctx, dockerclient.PingOptions{})
		if pingErr == nil {
			log.Debug("daemon ready", slog.String("node", node.name))

			return nil
		}

		if time.Now().After(deadline) {
			return fmt.Errorf(
				"daemon on node %q did not become ready within %s: %w",
				node.name,
				daemonReadyWait,
				pingErr,
			)
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for daemon %q: %w", node.name, ctx.Err())
		case <-ticker.C:
		}
	}
}

func (*DinDProvider) initSwarm(ctx context.Context, manager *dindNode) (swarm.JoinTokens, error) {
	cli, err := newInnerClient(manager.hostPort)
	if err != nil {
		return swarm.JoinTokens{}, err
	}
	defer cli.Close()

	_, err = cli.SwarmInit(ctx, dockerclient.SwarmInitOptions{
		ListenAddr:    "0.0.0.0:" + swarmManagePort,
		AdvertiseAddr: manager.bridgeIP,
	})
	if err != nil {
		return swarm.JoinTokens{}, fmt.Errorf("swarm init on %q: %w", manager.name, err)
	}

	info, err := cli.SwarmInspect(ctx, dockerclient.SwarmInspectOptions{})
	if err != nil {
		return swarm.JoinTokens{}, fmt.Errorf("swarm inspect on %q: %w", manager.name, err)
	}

	return info.Swarm.JoinTokens, nil
}

func (*DinDProvider) joinWorkers(
	ctx context.Context,
	managerBridgeIP string,
	workers []*dindNode,
	workerToken string,
) error {
	remoteAddr := managerBridgeIP + ":" + swarmManagePort

	for _, worker := range workers {
		cli, err := newInnerClient(worker.hostPort)
		if err != nil {
			return err
		}

		_, err = cli.SwarmJoin(ctx, dockerclient.SwarmJoinOptions{
			ListenAddr:    "0.0.0.0:" + swarmManagePort,
			AdvertiseAddr: worker.bridgeIP,
			RemoteAddrs:   []string{remoteAddr},
			JoinToken:     workerToken,
		})
		cli.Close()

		if err != nil {
			return fmt.Errorf("swarm join on %q: %w", worker.name, err)
		}
	}

	return nil
}

func (*DinDProvider) waitForSwarmReady(
	ctx context.Context,
	manager *dindNode,
	totalNodes int,
) error {
	cli, err := newInnerClient(manager.hostPort)
	if err != nil {
		return err
	}
	defer cli.Close()

	deadline := time.Now().Add(swarmReadyWait)

	ticker := time.NewTicker(dindPollInterval)
	defer ticker.Stop()

	for {
		listed, listErr := cli.NodeList(ctx, dockerclient.NodeListOptions{})
		if listErr == nil {
			ready := 0

			for idx := range listed.Items {
				if listed.Items[idx].Status.State == swarm.NodeStateReady {
					ready++
				}
			}

			if ready == totalNodes {
				return nil
			}
		}

		if time.Now().After(deadline) {
			return fmt.Errorf(
				"swarm did not reach %d ready nodes within %s: %w",
				totalNodes,
				swarmReadyWait,
				errSwarmNotReady,
			)
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for swarm ready: %w", ctx.Err())
		case <-ticker.C:
		}
	}
}

func (*DinDProvider) buildCluster(
	spec *Spec,
	nodes []*dindNode,
	tokens swarm.JoinTokens,
) *Cluster {
	clusterNodes := make([]Node, len(nodes))
	for idx, node := range nodes {
		addr := fmt.Sprintf("127.0.0.1:%d", node.hostPort)
		clusterNodes[idx] = Node{
			Name:       node.name,
			Role:       node.role,
			Addr:       addr,
			DockerHost: "tcp://" + addr,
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

// ensureImage pulls imgRef if it is not already present on the host daemon.
// It drains the pull response stream so the daemon completes the download.
func (p *DinDProvider) ensureImage(ctx context.Context, imgRef string, log *slog.Logger) error {
	pullStream, err := p.hostClient.ImagePull(ctx, imgRef, dockerclient.ImagePullOptions{})
	if err != nil {
		return fmt.Errorf("pull DinD image %q: %w", imgRef, err)
	}
	defer pullStream.Close()

	buf := make([]byte, 32*1024) //nolint:mnd // 32 KiB read buffer, not a domain constant

	var total int64

	for {
		nRead, readErr := pullStream.Read(buf)
		total += int64(nRead)

		if readErr != nil {
			break
		}
	}

	log.Debug("DinD image ready", slog.String("image", imgRef), slog.Int64("bytes", total))

	return nil
}

func (p *DinDProvider) cleanup(ctx context.Context, envID string, log *slog.Logger) {
	args := make(dockerclient.Filters).Add("label", LabelFilter(envID))

	containers, err := p.hostClient.ContainerList(
		ctx,
		dockerclient.ContainerListOptions{All: true, Filters: args},
	)
	if err != nil {
		log.Warn(
			"cleanup: list containers",
			slog.String("envid", envID),
			slog.String("err", err.Error()),
		)
	}

	for idx := range containers.Items {
		ctrID := containers.Items[idx].ID

		_, rmErr := p.hostClient.ContainerRemove(
			ctx,
			ctrID,
			dockerclient.ContainerRemoveOptions{Force: true},
		)
		if rmErr != nil {
			log.Warn(
				"cleanup: remove container",
				slog.String("id", ctrID),
				slog.String("err", rmErr.Error()),
			)
		}
	}

	nets, err := p.hostClient.NetworkList(ctx, dockerclient.NetworkListOptions{Filters: args})
	if err != nil {
		log.Warn(
			"cleanup: list networks",
			slog.String("envid", envID),
			slog.String("err", err.Error()),
		)
	}

	for idx := range nets.Items {
		netID := nets.Items[idx].ID

		_, rmErr := p.hostClient.NetworkRemove(ctx, netID, dockerclient.NetworkRemoveOptions{})
		if rmErr != nil {
			log.Warn(
				"cleanup: remove network",
				slog.String("id", netID),
				slog.String("err", rmErr.Error()),
			)
		}
	}
}

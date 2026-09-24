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

// Package agent implements the agent-side WebSocket transport to the controller.
package agent

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/google/uuid"

	"github.com/leinardi/runhold/internal/agent/collector"
	"github.com/leinardi/runhold/internal/agent/dockerhealth"
	"github.com/leinardi/runhold/internal/agent/executor"
	"github.com/leinardi/runhold/internal/agent/logstream"
	"github.com/leinardi/runhold/internal/agent/termsession"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const (
	// defaultHeartbeatInterval is the cadence used when the process was not given one — see
	// WithHeartbeatInterval. It matches controller.heartbeat_interval's own default, so a client
	// built without the option behaves like a configured one.
	defaultHeartbeatInterval = 30 * time.Second
	backoffMin               = 1 * time.Second
	backoffMax               = 60 * time.Second
	// composeCapabilityTimeout is the ceiling on one capability evaluation. The evaluation runs
	// inline in sendHeartbeat, so the budget actually used is capped at half the configured
	// heartbeat interval as well (see capabilityBudget): the interval is operator-set with a 5 s
	// floor, and a fixed 10 s would displace the next heartbeat rather than delay this one at the
	// low end of that range.
	composeCapabilityTimeout = 10 * time.Second
	// composeDeclarationsInterval is how often the whole declared project set is republished. Set
	// to the collector's own resync interval so declarations and the inventory they are matched
	// against are refreshed on the same cadence -- a declaration set much older than the resources
	// it is compared with is how a removed volume keeps a project claiming it.
	composeDeclarationsInterval = 5 * time.Minute
	// composeDeclarationsRetryInterval is the shorter cadence used after an acquisition that could
	// not enumerate everything. An incomplete set means coverage is unknown, which suppresses
	// "safe to remove" answers, so it is worth re-trying sooner than the full interval.
	composeDeclarationsRetryInterval = 60 * time.Second
	// composeDeclarationsTimeout bounds one acquisition. It shells out once per project per
	// subcommand, so it is allowed more than a capability evaluation -- but still finite, since a
	// hung CLI must delay a snapshot rather than wedge the session.
	composeDeclarationsTimeout = 60 * time.Second
	// diskTelemetryTimeout bounds one disk sample. It statfs's a path and asks the engine for a
	// full `docker system df`, the second of which walks every image, container and volume -- on a
	// busy host that is slow, and a slow answer must expire rather than pile a second sample on top
	// of the first. An expired sample simply leaves the previous reading in place, which the
	// controller can already tell is old from its CollectedAt.
	diskTelemetryTimeout = 30 * time.Second
)

// Client dials the controller and maintains a persistent WebSocket session.
type Client struct {
	controllerURL string
	agentID       string
	rawToken      string
	hello         *wire.HelloPayload
	probe         *dockerhealth.Probe
	coll          *collector.Collector
	exec          *executor.Executor
	logMgr        *logstream.Manager
	termMgr       *termsession.Manager
	// logRing holds this agent's own recent log output, for agentlogs.start; nil when the process
	// was not given one, and the stream then ends saying so.
	logRing *logger.Ring
	tlsCfg  *tls.Config

	// capability reports Compose refresh capability, nil when this process was not given one to
	// report. It is called every heartbeat because capability decays -- a CLI can go missing, a
	// file's permissions can change -- while the session stays up. The builder behind it resolves and
	// stamps the plugin every time and forks it only when the binary changes, and at least hourly.
	capability CapabilityFunc

	// declarations produces the agent's whole declared Compose project set, nil when this process
	// was not given one to produce. Published on its own cadence rather than on the heartbeat: it
	// is inventory, it is bigger, and it changes on the timescale of a config edit rather than of a
	// health transition.
	declarations DeclarationsFunc

	// heartbeatInterval is the configured heartbeat cadence; 0 means "not configured", which
	// heartbeatEvery resolves to defaultHeartbeatInterval. Read once per session by the heartbeat
	// loop and never written after construction.
	heartbeatInterval time.Duration

	// telemetry samples this host's disk, nil when this process was not given a sampler.
	// telemetryInterval is how often it is called; both are set together by WithDiskTelemetry, and
	// a zero interval means the operator disabled sampling.
	//
	// Sampled on its own cadence rather than on the heartbeat because the two answer questions of
	// different sizes: a heartbeat is a few bytes about liveness every 30 seconds, a disk sample
	// walks every image and volume on the host. What the heartbeat carries is the most recent
	// sample, whenever it was taken -- which is why the sample carries its own CollectedAt.
	telemetry         TelemetryFunc
	telemetryInterval time.Duration
	// diskSample is the most recent sample, nil until one is taken. Atomic because the sampling
	// loop writes it while the heartbeat loop reads it.
	diskSample atomic.Pointer[wire.DiskTelemetry]

	helloMu  sync.Mutex    // protects hello payload updates from probe callbacks
	mu       sync.Mutex    // protects concurrent wsjson.Write calls on the same conn
	notifyCh chan struct{} // probe signals an immediate hello+heartbeat on this channel
}

// New creates a Client. probe is used to update hello and heartbeat payloads on
// Docker daemon state transitions. coll drives inventory collection. exec handles
// synchronous action.request messages. logMgr handles log streaming. termMgr handles
// terminal (exec) sessions.
// tlsCfg is applied to the WebSocket dial; pass nil to use the system default.
func New(
	controllerURL, agentID, rawToken string,
	hello *wire.HelloPayload,
	probe *dockerhealth.Probe,
	coll *collector.Collector,
	exec *executor.Executor,
	logMgr *logstream.Manager,
	termMgr *termsession.Manager,
	tlsCfg *tls.Config,
) *Client {
	cli := &Client{
		controllerURL: controllerURL,
		agentID:       agentID,
		rawToken:      rawToken,
		hello:         hello,
		probe:         probe,
		coll:          coll,
		exec:          exec,
		logMgr:        logMgr,
		termMgr:       termMgr,
		tlsCfg:        tlsCfg,
		notifyCh:      make(chan struct{}, 1),
	}

	// Register a probe callback to update the hello payload and trigger an
	// immediate hello+heartbeat when the Docker engine state changes.
	probe.OnChange(func(snap dockerhealth.Snapshot) {
		cli.helloMu.Lock()

		cli.hello.DockerAvailable = snap.Available
		cli.hello.DockerError = snap.ErrMsg

		if snap.Available && snap.Info != nil {
			cli.hello.Hostname = snap.Info.Hostname
			cli.hello.OS = snap.Info.OS
			cli.hello.Arch = snap.Info.Arch
			cli.hello.EngineVersion = snap.Info.EngineVersion
			cli.hello.SwarmRole = snap.Info.SwarmRole
			cli.hello.SelfNodeID = snap.Info.SwarmNodeID
		} else {
			// Docker unavailable: SelfNodeID must not keep reporting a stale prior value, since
			// "unknown" (Docker unavailable) must never be conflated with "non-Swarm, empty node
			// ID" — see HelloPayload.SelfNodeID.
			cli.hello.SelfNodeID = ""
		}

		cli.helloMu.Unlock()

		// Signal heartbeat loop to send immediately (non-blocking; drop if already pending).
		select {
		case cli.notifyCh <- struct{}{}:
		default:
		}
	})

	return cli
}

// CapabilityFunc evaluates the agent's current Compose capability. Returning nil means "no answer
// right now", which the controller reads as not-yet-reported — transient, and never as eligible.
type CapabilityFunc func(ctx context.Context) *wire.ComposeCapability

// WithLogRing gives the client the ring this process's logger writes to, so a browser can follow
// the agent's own logs (agentlogs.start). Returns cli, for chaining at construction.
func (cli *Client) WithLogRing(ring *logger.Ring) *Client {
	cli.logRing = ring

	return cli
}

// WithComposeCapability installs the Compose capability reporter and returns cli, for chaining at
// construction. Separate from New because most of what New takes is required and this is not: an
// agent build with no Compose support simply never reports one, which its advertised protocol
// version — not this — is what tells the controller.
func (cli *Client) WithComposeCapability(capability CapabilityFunc) *Client {
	cli.capability = capability

	return cli
}

// DeclarationsFunc produces the agent's whole declared Compose project set for one generation.
// generation is supplied rather than kept by the producer, because it counts within a session and
// the session belongs to the client.
type DeclarationsFunc func(ctx context.Context, generation int64) *wire.ComposeProjectsSnapshot

// WithComposeDeclarations installs the declared-project-set publisher and returns cli, for chaining
// at construction. An agent that was given none simply never publishes, and the controller keeps
// whatever that agent last said -- which is correct: silence is not evidence that a project is gone.
func (cli *Client) WithComposeDeclarations(declarations DeclarationsFunc) *Client {
	cli.declarations = declarations

	return cli
}

// TelemetryFunc takes one reading of this host's disk. Returning nil means no reading could be
// taken, which the controller stores as absent -- never as zero bytes used, which would report a
// full disk as an empty one.
type TelemetryFunc func(ctx context.Context) *wire.DiskTelemetry

// WithDiskTelemetry installs the host disk sampler and its cadence, returning cli for chaining at
// construction. A nil sampler or a non-positive interval disables sampling, and an agent that
// samples nothing simply never reports a reading -- silence, which is what an operator who set
// telemetry.disk_interval to 0 asked for.
func (cli *Client) WithDiskTelemetry(sample TelemetryFunc, interval time.Duration) *Client {
	if sample == nil || interval <= 0 {
		return cli
	}

	cli.telemetry = sample
	cli.telemetryInterval = interval

	return cli
}

// WithHeartbeatInterval sets the heartbeat cadence and returns cli, for chaining at construction.
// A non-positive interval is ignored so a caller holding an unset config keeps
// defaultHeartbeatInterval — a zero here would otherwise panic time.NewTicker.
func (cli *Client) WithHeartbeatInterval(interval time.Duration) *Client {
	if interval > 0 {
		cli.heartbeatInterval = interval
	}

	return cli
}

// heartbeatEvery is the cadence a client with this configured interval actually beats at.
func heartbeatEvery(configured time.Duration) time.Duration {
	if configured <= 0 {
		return defaultHeartbeatInterval
	}

	return configured
}

// Run connects to the controller and reconnects on failure until ctx is canceled.
func (cli *Client) Run(ctx context.Context) {
	backoff := backoffMin

	for {
		err := cli.connect(ctx)
		if ctx.Err() != nil {
			return
		}

		if err != nil {
			logger.L().Warn("agent transport disconnected",
				slog.String("err", err.Error()),
				slog.Duration("retry_in", backoff),
			)
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}

		if backoff < backoffMax {
			backoff = min(backoff*2, backoffMax)
		}
	}
}

// currentHello returns the Hello payload to actually put on the wire: the cached payload with
// every probe-derived field overlaid from the probe's own current snapshot.
//
// The cached cli.hello is only refreshed by the OnChange callback, which fires on an *availability*
// transition. The probe refreshes snap.Info on every poll cycle even while Available stays
// continuously true (dockerhealth.Probe.setAvailable), so a mid-session Swarm join or leave —
// Docker reachable throughout — never triggers OnChange and never updates the cache. Sending the
// cache verbatim on connect would then re-assert a stale SelfNodeID, and the hub binds
// agent_node_bindings from exactly that field: the agent would be rebound to the node it used to
// run on until the first heartbeat corrected it, up to a full heartbeat interval later. Same
// reasoning as sendHeartbeat's, which reads the snapshot directly for the same reason.
//
// The overlay follows OnChange's rules exactly, including that an unavailable Docker clears
// SelfNodeID rather than leaving a stale value — "unknown" must never be conflated with
// "confirmed non-Swarm" (see HelloPayload.SelfNodeID).
func (cli *Client) currentHello() wire.HelloPayload {
	cli.helloMu.Lock()
	helloCopy := *cli.hello
	cli.helloMu.Unlock()

	snap := cli.probe.Snapshot()

	helloCopy.DockerAvailable = snap.Available
	helloCopy.DockerError = snap.ErrMsg

	if snap.Available && snap.Info != nil {
		helloCopy.Hostname = snap.Info.Hostname
		helloCopy.OS = snap.Info.OS
		helloCopy.Arch = snap.Info.Arch
		helloCopy.EngineVersion = snap.Info.EngineVersion
		helloCopy.SwarmRole = snap.Info.SwarmRole
		helloCopy.SelfNodeID = snap.Info.SwarmNodeID
	} else {
		helloCopy.SelfNodeID = ""
	}

	return helloCopy
}

func (cli *Client) connect(ctx context.Context) error {
	connectURL := cli.controllerURL + "/api/agents/connect"
	bearer := cli.agentID + ":" + cli.rawToken

	wsOpts := &websocket.DialOptions{
		HTTPHeader: map[string][]string{
			"Authorization": {"Bearer " + bearer},
		},
		HTTPClient: &http.Client{
			Transport: &http.Transport{TLSClientConfig: cli.tlsCfg},
		},
	}

	conn, httpResp, err := websocket.Dial(ctx, connectURL, wsOpts)
	if err != nil {
		return fmt.Errorf("dial controller: %w", err)
	}

	if httpResp != nil && httpResp.Body != nil {
		httpResp.Body.Close()
	}

	conn.SetReadLimit(wire.MaxMessageBytes)

	defer conn.CloseNow() //nolint:errcheck // best-effort close on session exit

	logger.L().Info("connected to controller", slog.String("url", connectURL))

	sessCtx, sessCancel := context.WithCancel(ctx)
	defer sessCancel()
	defer cli.termMgr.StopAll()

	sendFn := cli.makeSendFn(sessCtx, conn)

	helloCopy := cli.currentHello()

	err = sendFn(wire.TypeHello, &helloCopy)
	if err != nil {
		return fmt.Errorf("send hello: %w", err)
	}

	// Launch collector goroutine; cancel session if it exits unexpectedly.
	go func() {
		cli.coll.Run(sessCtx, sendFn)
		sessCancel()
	}()

	// Launch heartbeat goroutine; cancel session if it exits unexpectedly.
	go func() {
		cli.heartbeatLoop(sessCtx, sendFn)
		sessCancel()
	}()

	// Declarations are published per session, starting at generation 1 on this connection: the
	// counter is only meaningful within a session, and the controller compares generations only
	// against one from the same session for exactly that reason.
	go cli.declarationsLoop(sessCtx, sendFn)

	// Sampling is per session, and on the process's first connect it starts immediately: that is
	// when the controller has no reading at all, and waiting a full interval would leave the first
	// heartbeats carrying nothing.
	go cli.telemetryLoop(sessCtx)

	return cli.readLoop(sessCtx, conn, sendFn)
}

func (cli *Client) makeSendFn(ctx context.Context, conn *websocket.Conn) collector.SendFn {
	return cli.makeSendFnWithID(ctx, conn, "")
}

// makeSendFnWithID returns a SendFn that uses fixedID as the envelope ID when non-empty,
// otherwise generates a fresh UUID per message. Use a non-empty fixedID for action
// replies so the hub can correlate the result with the pending request channel.
func (cli *Client) makeSendFnWithID(
	ctx context.Context,
	conn *websocket.Conn,
	fixedID string,
) collector.SendFn {
	return func(msgType wire.MessageType, payload any) error {
		data, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("marshal payload: %w", err)
		}

		envID := fixedID
		if envID == "" {
			envID = uuid.New().String()
		}

		env := wire.Envelope{
			Type:    msgType,
			ID:      envID,
			TS:      time.Now().UTC(),
			Payload: data,
		}

		cli.mu.Lock()
		defer cli.mu.Unlock()

		err = wsjson.Write(ctx, conn, env)
		if err != nil {
			return fmt.Errorf("write envelope: %w", err)
		}

		return nil
	}
}

func (cli *Client) readLoop(
	ctx context.Context,
	conn *websocket.Conn,
	sendFn collector.SendFn,
) error {
	for {
		var env wire.Envelope

		err := wsjson.Read(ctx, conn, &env)
		if err != nil {
			if ctx.Err() != nil || websocket.CloseStatus(err) != -1 {
				return nil //nolint:nilerr // normal WebSocket close is not a session error
			}

			return fmt.Errorf("read: %w", err)
		}

		cli.handleIncoming(ctx, &env, conn, sendFn)
	}
}

func (cli *Client) handleIncoming(
	ctx context.Context,
	env *wire.Envelope,
	conn *websocket.Conn,
	sendFn collector.SendFn,
) {
	//nolint:exhaustive // default case ignores all agent-originated message types
	switch env.Type {
	case wire.TypeActionRequest:
		cli.handleActionRequest(ctx, env, conn, sendFn)
	case wire.TypeTerminalInput:
		cli.handleTerminalInput(env)
	case wire.TypeTerminalResize:
		cli.handleTerminalResize(ctx, env)
	case wire.TypePing:
		handlePing(env, cli.makeSendFnWithID(ctx, conn, env.ID))
	default:
		// All other message types are agent-originated; the controller never sends them.
	}
}

// handlePing answers the controller's liveness probe. reply is a send function already bound to the
// ping's envelope ID, which is what correlates the two halves.
//
// The probe is answered from the read loop itself, synchronously and without touching Docker: what
// the controller is asking is whether this socket still carries messages, and routing the answer
// through anything that can block would turn a slow local daemon into a closed session.
func handlePing(env *wire.Envelope, reply collector.SendFn) {
	var ping wire.PingPayload

	jsonErr := json.Unmarshal(env.Payload, &ping)
	if jsonErr != nil {
		// A malformed payload is still a ping. The echoed envelope ID is what proves liveness, so
		// answer with an empty timestamp rather than staying silent and being counted as a miss.
		ping = wire.PingPayload{}
	}

	err := reply(wire.TypePong, ping)
	if err != nil {
		logger.L().Warn("send pong", slog.String("err", err.Error()))
	}
}

func (cli *Client) handleActionRequest(
	ctx context.Context,
	env *wire.Envelope,
	conn *websocket.Conn,
	sendFn collector.SendFn,
) {
	var req wire.ActionRequestPayload

	err := json.Unmarshal(env.Payload, &req)
	if err != nil {
		logger.L().Warn("unmarshal action request",
			slog.String("err", err.Error()),
		)

		return
	}

	// replySendFn echoes the request envelope ID so the hub can correlate the
	// action.result with the pending request channel (keyed by request envelope ID).
	replySendFn := cli.makeSendFnWithID(ctx, conn, env.ID)

	//nolint:exhaustive // default case routes all synchronous actions to the executor
	switch req.Action {
	case wire.ActionLogsStart:
		cli.handleLogsStart(ctx, &req, sendFn)
	case wire.ActionLogsStop:
		cli.handleLogsStop(&req, sendFn)
	case wire.ActionAgentLogsStart:
		cli.handleAgentLogsStart(ctx, &req, sendFn)
	case wire.ActionServiceLogsStart:
		cli.handleServiceLogsStart(ctx, &req, sendFn)
	case wire.ActionTerminalStart:
		cli.handleTerminalStart(ctx, &req, sendFn)
	case wire.ActionTerminalStop:
		cli.handleTerminalStop(&req, sendFn)
	default:
		// Run synchronous actions in a goroutine so the read loop is not blocked.
		go func() {
			result := cli.exec.Execute(ctx, &req)

			sendErr := replySendFn(wire.TypeActionResult, result)
			if sendErr != nil {
				logger.L().Warn("send action result",
					slog.String("operation_id", req.OperationID),
					slog.String("err", sendErr.Error()),
				)
			}
		}()
	}
}

func (cli *Client) handleLogsStart(
	ctx context.Context,
	req *wire.ActionRequestPayload,
	sendFn collector.SendFn,
) {
	streamID, opts := logsStartParams(req)

	// Start is non-blocking: it launches a goroutine that streams and sends chunks.
	cli.logMgr.Start(ctx, streamID, req.TargetID, opts, sendFn)

	sendLogsStartResult(req, streamID, nil, sendFn)
}

// handleServiceLogsStart streams a Swarm service's logs. It takes logs.start's parameters, with
// until parsed here: the Engine ignores until for a service, so the agent enforces it itself.
func (cli *Client) handleServiceLogsStart(
	ctx context.Context,
	req *wire.ActionRequestPayload,
	sendFn collector.SendFn,
) {
	streamID, opts := logsStartParams(req)
	serviceOpts := dockerclient.ServiceLogOptions{
		Tail:       opts.Tail,
		Follow:     opts.Follow,
		Timestamps: opts.Timestamps,
		Since:      opts.Since,
	}

	if opts.Until != "" {
		// The controller validated it as RFC3339 already; a value that still does not parse is
		// refused rather than read as unbounded.
		until, err := time.Parse(time.RFC3339, opts.Until)
		if err != nil {
			sendLogsStartResult(req, streamID, &wire.ErrorPayload{
				Code:    wire.ErrorCodeInternal,
				Message: "invalid service logs start params: until must be RFC3339",
			}, sendFn)

			return
		}

		serviceOpts.Until = until
	}

	cli.logMgr.StartService(ctx, streamID, req.TargetID, serviceOpts, sendFn)

	sendLogsStartResult(req, streamID, nil, sendFn)
}

// logsStartParams reads the parameters logs.start and servicelogs.start share.
func logsStartParams(req *wire.ActionRequestPayload) (string, dockerclient.LogStreamOptions) {
	return req.Params["stream_id"], dockerclient.LogStreamOptions{
		Tail:       req.Params["tail"],
		Follow:     req.Params["follow"] == "true",
		Timestamps: req.Params["timestamps"] == "true",
		Since:      req.Params["since"],
		Until:      req.Params["until"],
	}
}

// sendLogsStartResult answers a log stream's start action: success, or failure with refusal.
func sendLogsStartResult(
	req *wire.ActionRequestPayload,
	streamID string,
	refusal *wire.ErrorPayload,
	sendFn collector.SendFn,
) {
	result := wire.ActionResultPayload{
		OperationID: req.OperationID,
		Status:      wire.ActionStatusSuccess,
	}

	if refusal != nil {
		result.Status = wire.ActionStatusFailure
		result.Error = refusal
	}

	sendErr := sendFn(wire.TypeActionResult, result)
	if sendErr != nil {
		logger.L().Warn("send logs start result",
			slog.String("action", string(req.Action)),
			slog.String("stream_id", streamID),
			slog.String("err", sendErr.Error()),
		)
	}
}

// handleAgentLogsStart streams this agent's own log output. Like logs.start it answers the action
// at once and delivers the lines as logs.chunk frames; a malformed request is refused outright.
func (cli *Client) handleAgentLogsStart(
	ctx context.Context,
	req *wire.ActionRequestPayload,
	sendFn collector.SendFn,
) {
	var start wire.AgentLogsStartPayload

	err := json.Unmarshal([]byte(req.Params[wire.AgentLogsStartParam]), &start)
	if err != nil || start.StreamID == "" || start.Tail < 0 {
		result := wire.ActionResultPayload{
			OperationID: req.OperationID,
			Status:      wire.ActionStatusFailure,
			Error: &wire.ErrorPayload{
				Code:    wire.ErrorCodeInternal,
				Message: "invalid agent logs start params",
			},
		}

		sendErr := sendFn(wire.TypeActionResult, result)
		if sendErr != nil {
			logger.L().Warn("send agent logs start result", slog.String("err", sendErr.Error()))
		}

		return
	}

	cli.logMgr.StartAgentLogs(ctx, start.StreamID, cli.logRing, start.Tail, start.Follow, sendFn)

	result := wire.ActionResultPayload{
		OperationID: req.OperationID,
		Status:      wire.ActionStatusSuccess,
	}

	sendErr := sendFn(wire.TypeActionResult, result)
	if sendErr != nil {
		logger.L().Warn("send agent logs start result",
			slog.String("stream_id", start.StreamID),
			slog.String("err", sendErr.Error()),
		)
	}
}

func (cli *Client) handleLogsStop(req *wire.ActionRequestPayload, sendFn collector.SendFn) {
	streamID := req.Params["stream_id"]
	cli.logMgr.Stop(streamID)

	result := wire.ActionResultPayload{
		OperationID: req.OperationID,
		Status:      wire.ActionStatusSuccess,
	}

	sendErr := sendFn(wire.TypeActionResult, result)
	if sendErr != nil {
		logger.L().Warn("send logs stop result",
			slog.String("stream_id", streamID),
			slog.String("err", sendErr.Error()),
		)
	}
}

func (cli *Client) handleTerminalStart(
	ctx context.Context,
	req *wire.ActionRequestPayload,
	sendFn collector.SendFn,
) {
	sessionID := req.Params["session_id"]

	var startParams wire.TerminalStartParams

	err := json.Unmarshal([]byte(req.Params["start"]), &startParams)
	if err != nil {
		logger.L().Warn("terminal start: unmarshal params",
			slog.String("session_id", sessionID),
			slog.String("err", err.Error()),
		)

		result := wire.ActionResultPayload{
			OperationID: req.OperationID,
			Status:      wire.ActionStatusFailure,
			Error: &wire.ErrorPayload{
				Code:    wire.ErrorCodeInternal,
				Message: "invalid terminal start params",
			},
		}

		sendErr := sendFn(wire.TypeActionResult, result)
		if sendErr != nil {
			logger.L().Warn("send terminal start result",
				slog.String("session_id", sessionID),
				slog.String("err", sendErr.Error()),
			)
		}

		return
	}

	// Start is non-blocking: it launches a goroutine that runs the exec session and sends
	// terminal.started/output/end frames as the session progresses.
	cli.termMgr.Start(ctx, sessionID, req.TargetID, startParams, sendFn)

	result := wire.ActionResultPayload{
		OperationID: req.OperationID,
		Status:      wire.ActionStatusSuccess,
	}

	sendErr := sendFn(wire.TypeActionResult, result)
	if sendErr != nil {
		logger.L().Warn("send terminal start result",
			slog.String("session_id", sessionID),
			slog.String("err", sendErr.Error()),
		)
	}
}

func (cli *Client) handleTerminalStop(req *wire.ActionRequestPayload, sendFn collector.SendFn) {
	sessionID := req.Params["session_id"]
	cli.termMgr.Stop(sessionID)

	result := wire.ActionResultPayload{
		OperationID: req.OperationID,
		Status:      wire.ActionStatusSuccess,
	}

	sendErr := sendFn(wire.TypeActionResult, result)
	if sendErr != nil {
		logger.L().Warn("send terminal stop result",
			slog.String("session_id", sessionID),
			slog.String("err", sendErr.Error()),
		)
	}
}

func (cli *Client) handleTerminalInput(env *wire.Envelope) {
	var payload wire.TerminalInputPayload

	err := json.Unmarshal(env.Payload, &payload)
	if err != nil {
		logger.L().Warn("unmarshal terminal input", slog.String("err", err.Error()))

		return
	}

	cli.termMgr.Input(payload.SessionID, payload.Data)
}

func (cli *Client) handleTerminalResize(ctx context.Context, env *wire.Envelope) {
	var payload wire.TerminalResizePayload

	err := json.Unmarshal(env.Payload, &payload)
	if err != nil {
		logger.L().Warn("unmarshal terminal resize", slog.String("err", err.Error()))

		return
	}

	cli.termMgr.Resize(ctx, payload.SessionID, uint(payload.Cols), uint(payload.Rows))
}

// heartbeatLoop sends periodic heartbeats and also reacts immediately whenever the
// probe signals a Docker engine state transition (via cli.notifyCh). On a transition
// the updated hello payload is re-sent so the hub refreshes engine metadata, followed
// by a heartbeat carrying the new docker health status.
func (cli *Client) heartbeatLoop(ctx context.Context, sendFn collector.SendFn) {
	ticker := time.NewTicker(heartbeatEvery(cli.heartbeatInterval))
	defer ticker.Stop()

	// Immediately, not on the first tick. The controller clears Compose capability on every
	// connect, so waiting for the tick would leave a full heartbeat interval in which a perfectly
	// capable agent reads as not-yet-reported and the console offers nothing.
	err := cli.sendHeartbeat(ctx, sendFn)
	if err != nil {
		return
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-cli.notifyCh:
			// Probe state changed — re-send hello with updated engine info so the hub
			// can refresh metadata, then send a heartbeat with the new health status.
			helloCopy := cli.currentHello()

			err := sendFn(wire.TypeHello, &helloCopy)
			if err != nil {
				logger.L().Warn("re-send hello failed", slog.String("err", err.Error()))

				return
			}

			err = cli.sendHeartbeat(ctx, sendFn)
			if err != nil {
				return
			}
		case <-ticker.C:
			err := cli.sendHeartbeat(ctx, sendFn)
			if err != nil {
				return
			}
		}
	}
}

// declarationsLoop publishes the whole declared project set for the life of one session.
//
// Immediately on connect -- which is also every reconnect, since a session is a connection -- then
// periodically. A set that could not be fully enumerated is retried on a shorter cadence, because
// until it succeeds the controller treats this agent's coverage as unknown and refuses to call
// anything safe to remove on its evidence.
//
// A send failure ends the loop rather than retrying: the session is going away, and the next
// connection republishes from generation 1 anyway.
func (cli *Client) declarationsLoop(ctx context.Context, sendFn collector.SendFn) {
	if cli.declarations == nil {
		return
	}

	var generation int64

	for {
		generation++

		complete := cli.publishDeclarations(ctx, sendFn, generation)

		wait := composeDeclarationsInterval
		if !complete {
			wait = composeDeclarationsRetryInterval
		}

		timer := time.NewTimer(wait)

		select {
		case <-ctx.Done():
			timer.Stop()

			return
		case <-timer.C:
		}
	}
}

// telemetryLoop refreshes the host disk sample for as long as the session lives.
//
// It takes samples and never sends them: what reaches the controller is whatever the next heartbeat
// picks up. Sending here would put a second writer on the connection for a fact that is already
// riding one, and would make the reading's arrival depend on the sampler's cadence rather than on
// the liveness signal it belongs to.
func (cli *Client) telemetryLoop(ctx context.Context) {
	if cli.telemetry == nil || cli.telemetryInterval <= 0 {
		return
	}

	ticker := time.NewTicker(cli.telemetryInterval)
	defer ticker.Stop()

	if cli.needsImmediateSample() {
		cli.sampleDisk(ctx)
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cli.sampleDisk(ctx)
		}
	}
}

// needsImmediateSample reports whether this session should sample before waiting for its first tick.
//
// Only when there is nothing worth carrying: the held sample survives reconnects, so a session that
// starts with a fresh one would be paying a full `docker system df` per reconnect -- which on a
// flapping connection is exactly the cost telemetry.disk_interval's floor exists to forbid. What
// the first heartbeat of a reconnect carries is the previous reading, and its own CollectedAt says
// how old it is.
func (cli *Client) needsImmediateSample() bool {
	held := cli.diskSample.Load()
	if held == nil {
		return true
	}

	return time.Since(held.CollectedAt) >= cli.telemetryInterval
}

// sampleDisk takes one bounded sample, keeping the previous reading when none could be taken.
//
// A nil result does not clear what is already stored: "this sample failed" is not evidence that the
// disk is no longer measurable, and the stored reading carries its own CollectedAt, so a reader can
// see for itself how old it has become.
func (cli *Client) sampleDisk(ctx context.Context) {
	sampleCtx, cancel := context.WithTimeout(ctx, diskTelemetryTimeout)
	defer cancel()

	sample := cli.telemetry(sampleCtx)
	if sample == nil {
		return
	}

	cli.diskSample.Store(sample)
}

// publishDeclarations acquires one snapshot and sends it, reporting whether it was complete.
func (cli *Client) publishDeclarations(
	ctx context.Context,
	sendFn collector.SendFn,
	generation int64,
) bool {
	declCtx, cancel := context.WithTimeout(ctx, composeDeclarationsTimeout)
	defer cancel()

	snapshot := cli.declarations(declCtx, generation)
	if snapshot == nil {
		return false
	}

	err := sendFn(wire.TypeComposeProjectsSnapshot, snapshot)
	if err != nil {
		logger.L().Warn("compose declarations publish failed", slog.String("err", err.Error()))

		return false
	}

	return snapshot.Complete
}

func (cli *Client) sendHeartbeat(ctx context.Context, sendFn collector.SendFn) error {
	snap := cli.probe.Snapshot()

	// Read directly from this heartbeat's own snapshot, not the cached cli.hello: the probe
	// refreshes snap.Info on every poll cycle even when Available stays continuously true
	// (dockerhealth.Probe.setAvailable), but cli.hello.SelfNodeID is only ever updated on an
	// availability transition (OnChange) — so a mid-session Swarm join/leave while Docker stays
	// reachable throughout would otherwise keep reporting a stale node ID.
	var selfNodeID string
	if snap.Available && snap.Info != nil {
		selfNodeID = snap.Info.SwarmNodeID
	}

	payload := wire.HeartbeatPayload{
		DockerAvailable: snap.Available,
		DockerError:     snap.ErrMsg,
		Report: wire.AgentReport{
			Version:    wire.AgentReportVersion,
			SelfNodeID: selfNodeID,
			Compose:    cli.composeCapability(ctx),
			// Whatever the sampler last produced, which is deliberately not sampled here: this is a
			// heartbeat, and it must not be delayed by a `docker system df` on a busy host.
			Disk: cli.diskSample.Load(),
		},
	}

	err := sendFn(wire.TypeHeartbeat, payload)
	if err != nil {
		logger.L().Warn("heartbeat failed", slog.String("err", err.Error()))

		return err
	}

	return nil
}

// composeCapability evaluates capability under its own deadline.
//
// Bounded because the evaluation touches the filesystem and shells out to the Compose CLI, and a
// hung probe must not stop the heartbeat itself: an agent that stopped heartbeating would be marked
// degraded over what is only an unanswerable question about Compose. What the deadline produces is
// a report the builder marks incomplete — an interrupted evaluation is not a decision about any
// project — which the controller reads as not-yet-reported and which resolves on the next heartbeat.
func (cli *Client) composeCapability(ctx context.Context) *wire.ComposeCapability {
	if cli.capability == nil {
		return nil
	}

	capCtx, cancel := context.WithTimeout(
		ctx,
		capabilityBudget(heartbeatEvery(cli.heartbeatInterval)),
	)
	defer cancel()

	return cli.capability(capCtx)
}

// capabilityBudget is how long one capability evaluation may take at a given heartbeat cadence.
//
// Half the interval, capped at composeCapabilityTimeout. The cap alone was enough when the cadence
// was a fixed 30 s constant; now that it is operator-set with a 5 s floor, a fixed 10 s would let a
// slow evaluation displace the next heartbeat instead of delaying this one — and an agent that stops
// heartbeating is marked degraded over what is only an unanswerable question about Compose.
func capabilityBudget(interval time.Duration) time.Duration {
	return min(composeCapabilityTimeout, interval/2)
}

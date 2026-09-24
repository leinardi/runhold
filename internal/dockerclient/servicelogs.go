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
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/swarm"

	"github.com/leinardi/runhold/internal/transport/wire"
)

// Everything in this file reads. Service logs are served by a manager's engine only, and nothing
// here inspects more than the service, its tasks and their nodes.

const (
	// serviceLogUntilGrace is how long a followed stream stays open past its until bound. A
	// manager aggregates lines from every node running a task, and a line a slow node wrote
	// just before until can reach the manager just after it.
	serviceLogUntilGrace = 2 * time.Second

	swarmObjectIDLen = 25
	maxHostnameLen   = 253

	detailTaskID = "com.docker.swarm.task.id"
	detailNodeID = "com.docker.swarm.node.id"

	// daemonLogErrorPrefix is what the daemon writes, on its system-error stream, when it cannot
	// read one task's logs. On a raw stream that is a bare line in the middle of the log.
	daemonLogErrorPrefix = "Error grabbing logs: "

	// readLogsNotSupportedText is the daemon's daemon/logger.ErrReadLogsNotSupported text. That
	// package cannot be imported here -- its plugin support needs modules this build does not
	// carry -- and the text is what arrives in the stream anyway.
	readLogsNotSupportedText = "configured logging driver does not support reading"
)

var (
	// ErrServiceLogsUnsupported is returned for a service whose spec has no container: a plugin
	// or network-attachment runtime writes no log at all.
	ErrServiceLogsUnsupported = errors.New("service has no container, so it has no logs to read")

	// ErrLogDriverUnsupported wraps a daemon's refusal to read a task's logs back because of the
	// logging driver that task's node uses.
	ErrLogDriverUnsupported = errors.New("logging driver does not support reading logs back")

	// errServiceLogFraming is a line that is not "<timestamp> <details> <message>" and not a
	// daemon error. It fails the stream closed: such a line could hold a details token nobody
	// parsed, and details can carry --log-opt labels and env values.
	errServiceLogFraming = errors.New("service log line has an unexpected shape")

	errDaemonLogRead = errors.New("daemon could not read a task's logs")
	errUntilReached  = errors.New("service log window reached its until bound")
)

// ServiceLogOptions configures a service log stream.
type ServiceLogOptions struct {
	Tail       string // number of lines from end, or "all"; empty = "100"
	Follow     bool
	Timestamps bool   // whether the lines handed to chunkFn carry TS
	Since      string // RFC3339 or Unix timestamp; empty = unbounded
	// Until is enforced here, not by the daemon: the Engine's service logs endpoint neither
	// sends nor parses an until bound. Zero means unbounded.
	Until time.Time
}

// ServiceLogInfo is what a manager knows about reading a service's logs before it asks.
type ServiceLogInfo struct {
	// Driver is the service's explicit logging driver, or "" when each node's daemon default
	// applies.
	Driver string
	// Readable is false only for an explicit driver the Engine cannot read back. With no explicit
	// driver each node's own default applies, which a manager cannot know for a worker, so the
	// service is reported readable and an unreadable node shows up as an in-band error instead.
	Readable bool
	// Multiplexed is whether the daemon frames the stream with stdcopy headers.
	Multiplexed bool
}

// ServiceLogTarget inspects serviceID and reports how its logs can be read.
func (cli *Client) ServiceLogTarget(ctx context.Context, serviceID string) (ServiceLogInfo, error) {
	svc, _, err := cli.docker.ServiceInspectWithRaw(ctx, serviceID, swarm.ServiceInspectOptions{})
	if err != nil {
		return ServiceLogInfo{}, fmt.Errorf("inspect service %q: %w", serviceID, err)
	}

	return serviceLogInfo(&svc.Spec.TaskTemplate)
}

func serviceLogInfo(template *swarm.TaskSpec) (ServiceLogInfo, error) {
	spec := template.ContainerSpec
	if spec == nil {
		return ServiceLogInfo{}, ErrServiceLogsUnsupported
	}

	// The daemon multiplexes a service's log stream exactly when the service has no TTY, on every
	// API version: api/server/router/swarm/helpers.go hands WriteLogStream "!tty" as its mux flag.
	// API 1.42 changed only the Content-Type header that announces it, and the docker CLI decides
	// its framing from the TTY alone for the same reason. A nil ContainerSpec -- the daemon's other
	// non-TTY case -- never reaches this line.
	info := ServiceLogInfo{Readable: true, Multiplexed: !spec.TTY}

	if template.LogDriver != nil && template.LogDriver.Name != "" {
		info.Driver = template.LogDriver.Name
		info.Readable = readableLogDrivers[info.Driver]
	}

	return info, nil
}

// ResolveTask returns taskID's replica slot (0 for a global task) and the node it was scheduled
// on. The manager's own engine is the source because it still knows tasks that were replaced,
// within Swarm's task-history retention, and their old lines are still in the log.
func (cli *Client) ResolveTask(
	ctx context.Context,
	taskID string,
) (slot int, nodeID string, err error) {
	task, _, err := cli.docker.TaskInspectWithRaw(ctx, taskID)
	if err != nil {
		return 0, "", fmt.Errorf("inspect task %q: %w", taskID, err)
	}

	return max(task.Slot, 0), task.NodeID, nil
}

// NodeHostname returns the hostname nodeID reports.
func (cli *Client) NodeHostname(ctx context.Context, nodeID string) (string, error) {
	node, _, err := cli.docker.NodeInspectWithRaw(ctx, nodeID)
	if err != nil {
		return "", fmt.Errorf("inspect node %q: %w", nodeID, err)
	}

	return node.Description.Hostname, nil
}

// serviceLogResolver is the attribution lookup: ResolveTask and NodeHostname.
type serviceLogResolver interface {
	ResolveTask(ctx context.Context, taskID string) (slot int, nodeID string, err error)
	NodeHostname(ctx context.Context, nodeID string) (string, error)
}

// serviceLogSource opens the daemon's stream for one service; follow is the effective value,
// which the until bound may have turned off.
type serviceLogSource func(ctx context.Context, follow bool) (io.ReadCloser, error)

// StreamServiceLogs streams serviceID's logs, aggregated across its tasks, invoking chunkFn for
// each batch. Every line carries the task that wrote it and that task's node. info is what
// ServiceLogTarget returned for the same service.
//
// It returns nil when the stream ended because until was reached, and ErrLogDriverUnsupported
// (wrapped) when a task's node cannot read its logs back.
func (cli *Client) StreamServiceLogs(
	ctx context.Context,
	serviceID string,
	opts ServiceLogOptions,
	info ServiceLogInfo,
	chunkFn LogChunkFn,
) error {
	tail := opts.Tail
	if tail == "" {
		tail = defaultLogTail
	}

	source := func(streamCtx context.Context, follow bool) (io.ReadCloser, error) {
		// Timestamps and details are always requested: the timestamp is what until is checked
		// against, and the details token is the only place the daemon says which task wrote a
		// line. What the caller asked for decides only what is handed on.
		reader, err := cli.docker.ServiceLogs(streamCtx, serviceID, container.LogsOptions{
			ShowStdout: true,
			ShowStderr: true,
			Follow:     follow,
			Timestamps: true,
			Details:    true,
			Tail:       tail,
			Since:      opts.Since,
		})
		if err != nil {
			return nil, fmt.Errorf("service logs %q: %w", serviceID, err)
		}

		return reader, nil
	}

	return streamServiceLogs(
		ctx,
		source,
		cli,
		&opts,
		info.Multiplexed,
		serviceLogUntilGrace,
		chunkFn,
	)
}

// streamServiceLogs owns the until bound entirely. The deadline context is created and read back
// here and nowhere else, so a caller cannot mistake its own cancellation for the window closing.
func streamServiceLogs(
	ctx context.Context,
	source serviceLogSource,
	resolver serviceLogResolver,
	opts *ServiceLogOptions,
	multiplexed bool,
	grace time.Duration,
	chunkFn LogChunkFn,
) error {
	follow := opts.Follow
	streamCtx, cancel := context.WithCancel(ctx)

	if !opts.Until.IsZero() {
		switch {
		case !opts.Until.After(time.Now()):
			// The window is already closed, so there is nothing to wait for: the stream ends at
			// the end of what the daemon has.
			follow = false
		case follow:
			cancel()

			streamCtx, cancel = context.WithDeadlineCause(
				ctx,
				opts.Until.Add(grace),
				errUntilReached,
			)
		}
	}

	defer cancel()

	parse := serviceLineParser(opts.Timestamps, opts.Until)
	// Attribution looks up with the caller's context, not the stream's: lines still buffered when
	// the until deadline fires are in the window and are delivered, and a lookup for one of them
	// must not fail on a deadline that only ended the reading.
	err := readServiceLogs(streamCtx, ctx, source, resolver, follow, multiplexed, parse, chunkFn)

	return untilOutcome(ctx, streamCtx, err)
}

// untilOutcome turns the stream's result into nil only when the until deadline is what ended it:
// the result is a cancellation, the child's cause is the until bound, and the caller's own
// context is still live. Any other error -- framing, a daemon read error, a driver refusal, a
// failed attribution lookup -- is returned as it is, even if it arrived as the deadline fired.
func untilOutcome(parent, child context.Context, err error) error {
	if parent.Err() != nil || !errors.Is(context.Cause(child), errUntilReached) {
		return err
	}

	if err == nil ||
		errors.Is(err, context.Canceled) ||
		errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, errUntilReached) {
		return nil
	}

	return err
}

func readServiceLogs(
	streamCtx, lookupCtx context.Context,
	source serviceLogSource,
	resolver serviceLogResolver,
	follow, multiplexed bool,
	parse logLineParser,
	chunkFn LogChunkFn,
) error {
	reader, err := source(streamCtx, follow)
	if err != nil {
		return err
	}

	defer reader.Close()

	attributor := newServiceLogAttributor(resolver)

	attributed := func(lines []wire.LogLine) error {
		attrErr := attributor.attribute(lookupCtx, lines)
		if attrErr != nil {
			return attrErr
		}

		return chunkFn(lines)
	}

	// One task's read error ends the whole stream in both framings. StdCopy forces it for a
	// multiplexed stream, which aborts on the system-error frame; a raw stream matches it so the
	// two do not disagree. Lines already delivered stay delivered, as with docker service logs.
	if multiplexed {
		err = demuxLogs(reader, parse, attributed)
	} else {
		err = rawLogs(reader, parse, attributed)
	}

	return classifyServiceLogError(err)
}

// classifyServiceLogError picks out a daemon that cannot read a task's logs because of its node's
// logging driver. The text arrives the same way in both framings -- as StdCopy's "error from
// daemon in stream" or as a raw error line -- so it is matched in the error's text.
func classifyServiceLogError(err error) error {
	if err == nil || errors.Is(err, ErrLogDriverUnsupported) {
		return err
	}

	text := err.Error()
	if !strings.Contains(text, readLogsNotSupportedText) {
		return err
	}

	if _, daemonText, found := strings.Cut(text, daemonLogErrorPrefix); found {
		text = daemonText
	}

	return logDriverError{daemonText: strings.TrimSpace(text)}
}

// logDriverError is an ErrLogDriverUnsupported whose text is the daemon's own, so the reason an
// operator is shown is what the engine said rather than a paraphrase of it.
type logDriverError struct {
	daemonText string
}

func (err logDriverError) Error() string { return err.daemonText }

func (logDriverError) Unwrap() error { return ErrLogDriverUnsupported }

// serviceLineParser parses one scanned line of a stream requested with timestamps and details.
// The daemon writes every message as "<timestamp> <details> <message>"
// (api/server/httputils/write_log_stream.go). It is pure: no I/O and no shared state, so both
// scanner goroutines can run it at once.
//
// One scanned line can hold several messages. The daemon splits an application line longer than
// its copy buffer into partial messages and only the last ends in a newline, and the manager
// interleaves every task's messages as they arrive -- so a partial from one task can be followed,
// on the same scanned line, by a continuation of its own or by another task's message. Each one
// carries its own prefix, and every prefix is cut off here: the details token holds --log-opt
// labels and env values, and only the task and node IDs in it may cross the wire. A continuation
// of the same task is joined onto its line; another task's message becomes a line of its own.
//
// Lines stamped after until are dropped one by one: order across tasks is not guaranteed, so a
// late line does not mean the rest are late too.
func serviceLineParser(timestamps bool, until time.Time) logLineParser {
	return func(text, stream string) ([]wire.LogLine, error) {
		if daemonText, isDaemonErr := strings.CutPrefix(text, daemonLogErrorPrefix); isDaemonErr {
			// The prefix is kept so the text reads the same as StdCopy's abort on a multiplexed
			// stream, and classifyServiceLogError finds the daemon's own words after it either way.
			return nil, fmt.Errorf("%w: %s%s", errDaemonLogRead, daemonLogErrorPrefix, daemonText)
		}

		var (
			lines       []wire.LogLine
			prevDetails string
			prevKept    bool
		)

		for _, segment := range splitServiceMessages(text) {
			msg, err := parseServiceMessage(segment)
			if err != nil {
				return nil, err
			}

			if msg.details != "" && msg.details == prevDetails {
				// A continuation shares its first part's timestamp, so it shares its fate too.
				if prevKept {
					lines[len(lines)-1].Line += msg.message
				}

				continue
			}

			prevDetails = msg.details
			prevKept = until.IsZero() || !msg.at.After(until)

			if !prevKept {
				continue
			}

			line := wire.LogLine{
				Stream: stream,
				Line:   msg.message,
				Task:   msg.taskID,
				Node:   msg.nodeID,
			}
			if timestamps {
				line.TS = msg.stamp
			}

			lines = append(lines, line)
		}

		return lines, nil
	}
}

// serviceMessage is one daemon message cut out of a scanned line.
type serviceMessage struct {
	stamp   string
	at      time.Time
	details string
	taskID  string
	nodeID  string
	message string
}

// parseServiceMessage cuts one "<timestamp> <details> <message>" message. Anything else fails the
// stream closed: it could hold a details token nobody parsed.
func parseServiceMessage(segment string) (serviceMessage, error) {
	stamp, rest, found := strings.Cut(segment, " ")
	if !found {
		return serviceMessage{}, errServiceLogFraming
	}

	lineTime, parseErr := time.Parse(time.RFC3339Nano, stamp)
	if parseErr != nil {
		return serviceMessage{}, errServiceLogFraming
	}

	details, message, found := strings.Cut(rest, " ")
	if !found {
		return serviceMessage{}, errServiceLogFraming
	}

	taskID, nodeID, err := swarmDetails(details)
	if err != nil {
		return serviceMessage{}, err
	}

	return serviceMessage{
		stamp:   stamp,
		at:      lineTime,
		details: details,
		taskID:  taskID,
		nodeID:  nodeID,
		message: message,
	}, nil
}

// swarmTaskKey is in every details token a service stream carries -- the Swarm executor stamps
// the task ID on every message -- and it is written unescaped, since query escaping leaves
// letters and dots alone.
const swarmTaskKey = detailTaskID + "="

// splitServiceMessages splits a scanned line at the start of every daemon message after the first.
// A message starts with a daemon timestamp, a space, a details token that is a well-formed
// key=value list holding the task key, and a space. That shape is recognized wherever the token
// sits and whatever task it names, so an embedded prefix is found by what every prefix is, not by
// matching the first message's token. Application text that merely mentions the key is not that
// shape and is left alone.
func splitServiceMessages(text string) []string {
	var starts []int

	for offset := 0; ; {
		idx := strings.Index(text[offset:], swarmTaskKey)
		if idx < 0 {
			break
		}

		keyPos := offset + idx
		offset = keyPos + len(swarmTaskKey)

		start, ok := embeddedMessageStart(text, keyPos)
		if ok && start > 0 {
			starts = append(starts, start)
		}
	}

	segments := make([]string, 0, len(starts)+1)
	prev := 0

	for _, start := range starts {
		segments = append(segments, text[prev:start])
		prev = start
	}

	return append(segments, text[prev:])
}

// embeddedMessageStart finds the timestamp that begins the message whose details token contains
// the task key at keyPos, and reports whether the text there really is a message prefix.
func embeddedMessageStart(text string, keyPos int) (int, bool) {
	tokenStart := strings.LastIndexByte(text[:keyPos], ' ') + 1
	if tokenStart == 0 {
		return 0, false
	}

	// A token that runs to the end of the text has no message after it, which the daemon never
	// writes; it is still cut off, so that parsing it fails the stream rather than forwarding it.
	tokenLen := strings.IndexByte(text[tokenStart:], ' ')
	if tokenLen < 0 {
		tokenLen = len(text) - tokenStart
	}

	_, _, err := swarmDetails(text[tokenStart : tokenStart+tokenLen])
	if err != nil {
		return 0, false
	}

	stampEnd := tokenStart - 1

	stampLen := trailingStampLen(text[:stampEnd])
	if stampLen == 0 {
		return 0, false
	}

	return stampEnd - stampLen, true
}

// daemonStampLens are the lengths the daemon's fixed-width RFC3339Nano stamp can have: with a Z
// zone, and with a numeric offset.
var daemonStampLens = [...]int{
	len("2006-01-02T15:04:05.000000000Z"),
	len("2006-01-02T15:04:05.000000000+07:00"),
}

// trailingStampLen returns the length of the daemon timestamp text ends with, or 0 when it does
// not end with one.
func trailingStampLen(text string) int {
	for _, stampLen := range daemonStampLens {
		if len(text) < stampLen {
			continue
		}

		_, err := time.Parse(time.RFC3339Nano, text[len(text)-stampLen:])
		if err == nil {
			return stampLen
		}
	}

	return 0
}

// swarmDetails reads the task and node IDs out of a details token, the daemon's sorted,
// comma-joined "key=value" list with both halves query-escaped. An ID that is not a well-formed
// Swarm ID is dropped; a token that is not a key=value list at all fails the stream.
func swarmDetails(details string) (taskID, nodeID string, err error) {
	if details == "" {
		return "", "", nil
	}

	for pair := range strings.SplitSeq(details, ",") {
		rawKey, rawValue, found := strings.Cut(pair, "=")
		if !found {
			return "", "", errServiceLogFraming
		}

		key, keyErr := url.QueryUnescape(rawKey)
		if keyErr != nil {
			return "", "", errServiceLogFraming
		}

		if key != detailTaskID && key != detailNodeID {
			continue
		}

		value, valueErr := url.QueryUnescape(rawValue)
		if valueErr != nil || !isSwarmObjectID(value) {
			continue
		}

		if key == detailTaskID {
			taskID = value
		} else {
			nodeID = value
		}
	}

	return taskID, nodeID, nil
}

// isSwarmObjectID reports whether id has the shape SwarmKit gives task and node IDs: 25
// lowercase letters and digits.
func isSwarmObjectID(id string) bool {
	if len(id) != swarmObjectIDLen {
		return false
	}

	for _, char := range id {
		if (char < 'a' || char > 'z') && (char < '0' || char > '9') {
			return false
		}
	}

	return true
}

// isLogHostname reports whether name is safe to show as a line's node: 1 to 253 of
// [A-Za-z0-9._-].
func isLogHostname(name string) bool {
	if name == "" || len(name) > maxHostnameLen {
		return false
	}

	for _, char := range name {
		switch {
		case char >= 'a' && char <= 'z', char >= 'A' && char <= 'Z', char >= '0' && char <= '9':
		case char == '.', char == '_', char == '-':
		default:
			return false
		}
	}

	return true
}

type taskAttribution struct {
	slot   int
	nodeID string
}

// serviceLogAttributor resolves each line's task to its slot and its node to a hostname, once per
// task and node for the life of one stream, negative answers included.
//
// It runs in the chunkFn wrapper, never in the scanners: deliverLines is the only goroutine that
// calls chunkFn, so these caches have exactly one writer and need no lock. Moving the lookup into
// the line parser would put two scanner goroutines on them.
type serviceLogAttributor struct {
	resolver serviceLogResolver
	tasks    map[string]taskAttribution
	hosts    map[string]string
}

func newServiceLogAttributor(resolver serviceLogResolver) *serviceLogAttributor {
	return &serviceLogAttributor{
		resolver: resolver,
		tasks:    make(map[string]taskAttribution),
		hosts:    make(map[string]string),
	}
}

// attribute fills in Slot and turns Node into a hostname. A task or node the engine no longer
// knows is not an error: the line keeps its task ID with no slot, or its node ID. Any other
// lookup failure ends the stream -- the engine serving the log could not answer an inspect, and a
// stream that silently loses its attribution is the one this exists to prevent.
func (attr *serviceLogAttributor) attribute(ctx context.Context, lines []wire.LogLine) error {
	for idx := range lines {
		line := &lines[idx]

		if line.Task != "" {
			task, err := attr.task(ctx, line.Task)
			if err != nil {
				return err
			}

			line.Slot = task.slot

			if line.Node == "" {
				line.Node = task.nodeID
			}
		}

		if line.Node != "" {
			host, err := attr.host(ctx, line.Node)
			if err != nil {
				return err
			}

			line.Node = host
		}
	}

	return nil
}

func (attr *serviceLogAttributor) task(
	ctx context.Context,
	taskID string,
) (taskAttribution, error) {
	cached, ok := attr.tasks[taskID]
	if ok {
		return cached, nil
	}

	slot, nodeID, err := attr.resolver.ResolveTask(ctx, taskID)
	if err != nil && !cerrdefs.IsNotFound(err) {
		return taskAttribution{}, fmt.Errorf("attribute service log line: %w", err)
	}

	resolved := taskAttribution{}
	if err == nil {
		resolved.slot = max(slot, 0)

		if isSwarmObjectID(nodeID) {
			resolved.nodeID = nodeID
		}
	}

	attr.tasks[taskID] = resolved

	return resolved, nil
}

func (attr *serviceLogAttributor) host(ctx context.Context, nodeID string) (string, error) {
	cached, ok := attr.hosts[nodeID]
	if ok {
		return cached, nil
	}

	hostname, err := attr.resolver.NodeHostname(ctx, nodeID)
	if err != nil && !cerrdefs.IsNotFound(err) {
		return "", fmt.Errorf("attribute service log line: %w", err)
	}

	resolved := nodeID
	if err == nil && isLogHostname(hostname) {
		resolved = hostname
	}

	attr.hosts[nodeID] = resolved

	return resolved, nil
}

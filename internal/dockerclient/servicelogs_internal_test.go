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
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	cerrdefs "github.com/containerd/errdefs"

	"github.com/leinardi/runhold/internal/transport/wire"
)

const (
	testTaskA = "aaaaaaaaaaaaaaaaaaaaaaaa1"
	testTaskB = "bbbbbbbbbbbbbbbbbbbbbbbb2"
	testNode  = "nnnnnnnnnnnnnnnnnnnnnnnn1"
	testStamp = "2026-03-01T10:00:00.000000000Z"
)

var (
	errResolverDown  = errors.New("resolver: daemon returned 500")
	errNoLines       = errors.New("chunkFn must not be called")
	errMultipleLines = errors.New("parser returned more than one line")
)

// singleLine adapts a parser to the cases that expect at most one line out: keep says whether a
// line came out, and more than one is reported as errMultipleLines.
func singleLine(parse logLineParser) func(text, stream string) (wire.LogLine, bool, error) {
	return func(text, stream string) (wire.LogLine, bool, error) {
		lines, err := parse(text, stream)

		switch len(lines) {
		case 0:
			return wire.LogLine{}, false, err
		case 1:
			return lines[0], true, err
		default:
			return wire.LogLine{}, false, errMultipleLines
		}
	}
}

// serviceDetails builds a details token the way the daemon does: sorted keys, comma-joined.
func serviceDetails(taskID, nodeID string, extra ...string) string {
	pairs := append([]string{}, extra...)
	pairs = append(pairs,
		"com.docker.swarm.node.id="+nodeID,
		"com.docker.swarm.service.id=ssssssssssssssssssssssss1",
		"com.docker.swarm.task.id="+taskID,
	)

	return strings.Join(pairs, ",")
}

func serviceLine(stamp, details, message string) string {
	return stamp + " " + details + " " + message
}

func TestServiceLineParser_ExtractsTaskAndNode(t *testing.T) {
	t.Parallel()

	parse := singleLine(serviceLineParser(true, time.Time{}))

	line, keep, err := parse(
		serviceLine(testStamp, serviceDetails(testTaskA, testNode), "hello world"),
		"stderr",
	)
	if err != nil || !keep {
		t.Fatalf("parse: keep=%t err=%v", keep, err)
	}

	want := wire.LogLine{
		TS:     testStamp,
		Stream: "stderr",
		Line:   "hello world",
		Task:   testTaskA,
		Node:   testNode,
	}
	if line != want {
		t.Errorf("line = %+v, want %+v", line, want)
	}
}

func TestServiceLineParser_TimestampOnlyWhenAsked(t *testing.T) {
	t.Parallel()

	line, keep, err := singleLine(serviceLineParser(false, time.Time{}))(
		serviceLine(testStamp, "", "hello"),
		"stdout",
	)
	if err != nil || !keep {
		t.Fatalf("parse: keep=%t err=%v", keep, err)
	}

	if line.TS != "" || line.Line != "hello" {
		t.Errorf("line = %+v, want no TS and the message alone", line)
	}
}

// TestServiceLineParser_OtherDetailsNeverEmitted guards the one property that makes asking the
// daemon for details safe: a --log-opt env or labels value is in the same token as the task ID,
// and none of it may reach any field of the emitted line.
func TestServiceLineParser_OtherDetailsNeverEmitted(t *testing.T) {
	t.Parallel()

	details := serviceDetails(testTaskA, testNode, "API_TOKEN=s3cr3t-value", "team=payments-label")

	line, keep, err := singleLine(serviceLineParser(true, time.Time{}))(
		serviceLine(testStamp, details, "ready"),
		"stdout",
	)
	if err != nil || !keep {
		t.Fatalf("parse: keep=%t err=%v", keep, err)
	}

	for _, field := range []string{line.TS, line.Stream, line.Line, line.Task, line.Node} {
		if strings.Contains(field, "s3cr3t") || strings.Contains(field, "payments") ||
			strings.Contains(field, "API_TOKEN") || strings.Contains(field, "service.id") {
			t.Fatalf("detail leaked into emitted line %+v", line)
		}
	}
}

func TestServiceLineParser_MalformedIDsRejected(t *testing.T) {
	t.Parallel()

	for _, badID := range []string{
		"",
		"AAAAAAAAAAAAAAAAAAAAAAAA1",    // uppercase
		"aaaaaaaaaaaaaaaaaaaaaaaa",     // 24
		"aaaaaaaaaaaaaaaaaaaaaaaa12",   // 26
		"aaaaaaaaaaaaaaaaaaaaaaa-1",    // punctuation
		"aaaaaaaaaaaaaaaaaaaaaaaa%201", // escaped space
	} {
		line, keep, err := singleLine(serviceLineParser(false, time.Time{}))(
			serviceLine(testStamp, serviceDetails(badID, badID), "x"), "stdout")
		if err != nil || !keep {
			t.Fatalf("id %q: keep=%t err=%v", badID, keep, err)
		}

		if line.Task != "" || line.Node != "" {
			t.Errorf("id %q was accepted: %+v", badID, line)
		}
	}
}

func TestServiceLineParser_EmptyDetailsHasNoAttribution(t *testing.T) {
	t.Parallel()

	line, keep, err := singleLine(serviceLineParser(false, time.Time{}))(
		testStamp+"  message with  spaces",
		"stdout",
	)
	if err != nil || !keep {
		t.Fatalf("parse: keep=%t err=%v", keep, err)
	}

	want := wire.LogLine{Stream: "stdout", Line: "message with  spaces"}
	if line != want {
		t.Errorf("line = %+v, want %+v", line, want)
	}
}

func TestServiceLineParser_UnexpectedShapeFails(t *testing.T) {
	t.Parallel()

	for _, text := range []string{
		"",
		"plain application output",
		testStamp,
		testStamp + " details-with-no-message",
		testStamp + " not-a-key-value-list message",
		testStamp + " %zz=value message",
		"2026-13-45T99:00:00Z " + serviceDetails(testTaskA, testNode) + " message",
	} {
		line, keep, err := singleLine(serviceLineParser(true, time.Time{}))(text, "stdout")
		if !errors.Is(err, errServiceLogFraming) || keep || line != (wire.LogLine{}) {
			t.Errorf(
				"parse(%q) = %+v keep=%t err=%v, want errServiceLogFraming and no line",
				text,
				line,
				keep,
				err,
			)
		}
	}
}

func TestServiceLineParser_DaemonErrorLineIsAnError(t *testing.T) {
	t.Parallel()

	line, keep, err := singleLine(serviceLineParser(true, time.Time{}))(
		"Error grabbing logs: node went away",
		"stdout",
	)
	if !errors.Is(err, errDaemonLogRead) || keep || line != (wire.LogLine{}) {
		t.Fatalf("parse = %+v keep=%t err=%v, want errDaemonLogRead and no line", line, keep, err)
	}

	if !strings.Contains(err.Error(), "node went away") {
		t.Errorf("err = %q, want it to carry the daemon's text", err)
	}
}

// staticResolver answers from maps and counts every call. It is only ever called from the
// delivery goroutine, which is what the attributor's lock-free caches rely on; the mutex exists so
// the test itself can read the counts, and so -race reports any second caller.
type staticResolver struct {
	mu        sync.Mutex
	slots     map[string]int
	taskNodes map[string]string
	hosts     map[string]string
	taskErr   error
	nodeErr   error
	taskCalls map[string]int
	nodeCalls map[string]int
}

func newStaticResolver() *staticResolver {
	return &staticResolver{
		slots:     map[string]int{testTaskA: 1, testTaskB: 2},
		taskNodes: map[string]string{testTaskA: testNode, testTaskB: testNode},
		hosts:     map[string]string{testNode: "worker-1.example"},
		taskCalls: map[string]int{},
		nodeCalls: map[string]int{},
	}
}

func (res *staticResolver) ResolveTask(
	_ context.Context,
	taskID string,
) (slot int, nodeID string, err error) {
	res.mu.Lock()
	defer res.mu.Unlock()

	res.taskCalls[taskID]++

	if res.taskErr != nil {
		return 0, "", res.taskErr
	}

	slot, ok := res.slots[taskID]
	if !ok {
		return 0, "", fmt.Errorf("inspect task %q: %w", taskID, cerrdefs.ErrNotFound)
	}

	return slot, res.taskNodes[taskID], nil
}

func (res *staticResolver) NodeHostname(_ context.Context, nodeID string) (string, error) {
	res.mu.Lock()
	defer res.mu.Unlock()

	res.nodeCalls[nodeID]++

	if res.nodeErr != nil {
		return "", res.nodeErr
	}

	host, ok := res.hosts[nodeID]
	if !ok {
		return "", fmt.Errorf("inspect node %q: %w", nodeID, cerrdefs.ErrNotFound)
	}

	return host, nil
}

// readerSource serves body once, as a raw or multiplexed stream, and records the follow value
// the stream was opened with.
type readerSource struct {
	mu     sync.Mutex
	body   func(ctx context.Context) io.ReadCloser
	follow []bool
}

func (src *readerSource) open(ctx context.Context, follow bool) (io.ReadCloser, error) {
	src.mu.Lock()
	src.follow = append(src.follow, follow)
	src.mu.Unlock()

	// The daemon serves a request without follow to the end of what it has and closes it, so a
	// body that waits on the stream's context gets one that has already ended. Without this, a
	// test whose until window closed before the stream opened would block forever rather than
	// fail.
	if !follow {
		ended, cancel := context.WithCancel(ctx)
		cancel()

		ctx = ended
	}

	return src.body(ctx), nil
}

// untilWindow is how far ahead a test puts the until bound when it needs the deadline path. It has
// to outlast the time between building the options and opening the stream, which under -race on a
// loaded machine can exceed tens of milliseconds; a window that closes first opens the stream
// without follow instead.
const untilWindow = 200 * time.Millisecond

func (src *readerSource) opened() []bool {
	src.mu.Lock()
	defer src.mu.Unlock()

	return append([]bool(nil), src.follow...)
}

func staticBody(text string) func(context.Context) io.ReadCloser {
	return func(context.Context) io.ReadCloser { return io.NopCloser(strings.NewReader(text)) }
}

// afterDeadlineBody blocks until the stream's context ends, then serves text and EOF: a line that
// arrives exactly as the until deadline fires.
func afterDeadlineBody(text string) func(context.Context) io.ReadCloser {
	return func(ctx context.Context) io.ReadCloser {
		pipeReader, pipeWriter := io.Pipe()

		go func() {
			<-ctx.Done()

			_, _ = pipeWriter.Write([]byte(text))
			_ = pipeWriter.Close()
		}()

		return pipeReader
	}
}

// blockingBody is a followed stream that never writes and fails with the context's error once
// the context ends, the way an HTTP body does.
func blockingBody(ctx context.Context) io.ReadCloser {
	pipeReader, pipeWriter := io.Pipe()

	go func() {
		<-ctx.Done()
		pipeWriter.CloseWithError(ctx.Err())
	}()

	return pipeReader
}

type collected struct {
	mu    sync.Mutex
	lines []wire.LogLine
	calls int
}

func (col *collected) chunk(lines []wire.LogLine) error {
	col.mu.Lock()
	defer col.mu.Unlock()

	col.calls++
	col.lines = append(col.lines, lines...)

	return nil
}

func (col *collected) all() []wire.LogLine {
	col.mu.Lock()
	defer col.mu.Unlock()

	return append([]wire.LogLine(nil), col.lines...)
}

func runServiceStream(
	ctx context.Context,
	src *readerSource,
	resolver serviceLogResolver,
	opts ServiceLogOptions,
	multiplexed bool,
	chunkFn LogChunkFn,
) error {
	return streamServiceLogs(
		ctx,
		src.open,
		resolver,
		&opts,
		multiplexed,
		10*time.Millisecond,
		chunkFn,
	)
}

func muxFrames(t *testing.T, frames ...func(stdout, stderr, systemErr io.Writer)) string {
	t.Helper()

	var buf bytes.Buffer

	stdout := newFrameWriter(&buf, frameStdout)
	stderr := newFrameWriter(&buf, frameStderr)
	systemErr := newFrameWriter(&buf, frameSystemErr)

	for _, frame := range frames {
		frame(stdout, stderr, systemErr)
	}

	return buf.String()
}

func write(
	target func(stdout, stderr, systemErr io.Writer) io.Writer,
	text string,
) func(io.Writer, io.Writer, io.Writer) {
	return func(stdout, stderr, systemErr io.Writer) {
		_, _ = io.WriteString(target(stdout, stderr, systemErr), text)
	}
}

func toStdout(stdout, _, _ io.Writer) io.Writer       { return stdout }
func toStderr(_, stderr, _ io.Writer) io.Writer       { return stderr }
func toSystemErr(_, _, systemErr io.Writer) io.Writer { return systemErr }

func TestStreamServiceLogs_UnexpectedShapeEmitsNoLine(t *testing.T) {
	t.Parallel()

	for _, multiplexed := range []bool{true, false} {
		body := "leaked=secret-looking detail line\n"
		if multiplexed {
			body = muxFrames(t, write(toStdout, body))
		}

		src := &readerSource{body: staticBody(body)}

		err := runServiceStream(
			t.Context(),
			src,
			newStaticResolver(),
			ServiceLogOptions{},
			multiplexed,
			func([]wire.LogLine) error { return errNoLines },
		)
		if !errors.Is(err, errServiceLogFraming) {
			t.Errorf("multiplexed=%t: err = %v, want errServiceLogFraming", multiplexed, err)
		}
	}
}

func TestStreamServiceLogs_DriverUnsupportedClassifiedInBothFramings(t *testing.T) {
	t.Parallel()

	daemonLine := daemonLogErrorPrefix + readLogsNotSupportedText + "\n"
	bodies := map[string]struct {
		body        string
		multiplexed bool
	}{
		"systemerr frame": {body: muxFrames(t, write(toSystemErr, daemonLine)), multiplexed: true},
		"raw line":        {body: daemonLine, multiplexed: false},
	}

	for name, tc := range bodies {
		src := &readerSource{body: staticBody(tc.body)}

		err := runServiceStream(
			t.Context(),
			src,
			newStaticResolver(),
			ServiceLogOptions{},
			tc.multiplexed,
			func([]wire.LogLine) error { return nil },
		)
		if !errors.Is(err, ErrLogDriverUnsupported) {
			t.Errorf("%s: err = %v, want ErrLogDriverUnsupported", name, err)

			continue
		}

		if err.Error() != readLogsNotSupportedText {
			t.Errorf(
				"%s: err text = %q, want the daemon's own %q",
				name,
				err.Error(),
				readLogsNotSupportedText,
			)
		}
	}
}

func TestStreamServiceLogs_OtherDaemonErrorIsPlain(t *testing.T) {
	t.Parallel()

	daemonLine := daemonLogErrorPrefix + "node abc is not available\n"

	for _, multiplexed := range []bool{true, false} {
		body := daemonLine
		if multiplexed {
			body = muxFrames(t, write(toSystemErr, daemonLine))
		}

		src := &readerSource{body: staticBody(body)}

		err := runServiceStream(
			t.Context(),
			src,
			newStaticResolver(),
			ServiceLogOptions{},
			multiplexed,
			func([]wire.LogLine) error { return nil },
		)
		if err == nil || errors.Is(err, ErrLogDriverUnsupported) {
			t.Errorf("multiplexed=%t: err = %v, want a plain stream error", multiplexed, err)

			continue
		}

		if !strings.Contains(err.Error(), "node abc is not available") {
			t.Errorf("multiplexed=%t: err = %q, want the daemon's text", multiplexed, err)
		}
	}
}

// TestStreamServiceLogs_LinesBeforeReadErrorStay pins what docker service logs also does: one
// task's read error ends the stream, and what was delivered before it stays delivered.
func TestStreamServiceLogs_LinesBeforeReadErrorStay(t *testing.T) {
	t.Parallel()

	good := serviceLine(testStamp, serviceDetails(testTaskA, testNode), "before") + "\n"
	src := &readerSource{body: staticBody(good + daemonLogErrorPrefix + "boom\n")}

	var col collected

	err := runServiceStream(
		t.Context(),
		src,
		newStaticResolver(),
		ServiceLogOptions{},
		false,
		col.chunk,
	)
	if !errors.Is(err, errDaemonLogRead) {
		t.Fatalf("err = %v, want errDaemonLogRead", err)
	}

	if lines := col.all(); len(lines) != 1 || lines[0].Line != "before" {
		t.Errorf("delivered = %+v, want the one line before the error", lines)
	}
}

// TestStreamServiceLogs_RawNeverThroughStdcopy feeds a raw stream whose first byte, '2', would be
// an unknown stdcopy stream id: had it gone through StdCopy it would fail on the first header.
func TestStreamServiceLogs_RawNeverThroughStdcopy(t *testing.T) {
	t.Parallel()

	body := serviceLine(testStamp, serviceDetails(testTaskA, testNode), "tty line\r") + "\n"
	src := &readerSource{body: staticBody(body)}

	var col collected

	err := runServiceStream(
		t.Context(),
		src,
		newStaticResolver(),
		ServiceLogOptions{},
		false,
		col.chunk,
	)
	if err != nil {
		t.Fatalf("err = %v", err)
	}

	lines := col.all()
	// bufio.ScanLines drops the TTY's trailing carriage return.
	if len(lines) != 1 || lines[0].Line != "tty line" || lines[0].Stream != "stdout" {
		t.Errorf("lines = %+v, want the one raw line on stdout", lines)
	}
}

func TestStreamServiceLogs_MultiplexedKeepsStreams(t *testing.T) {
	t.Parallel()

	body := muxFrames(t,
		write(toStdout, serviceLine(testStamp, serviceDetails(testTaskA, testNode), "out")+"\n"),
		write(toStderr, serviceLine(testStamp, serviceDetails(testTaskB, testNode), "err")+"\n"),
	)
	src := &readerSource{body: staticBody(body)}

	var col collected

	err := runServiceStream(
		t.Context(),
		src,
		newStaticResolver(),
		ServiceLogOptions{},
		true,
		col.chunk,
	)
	if err != nil {
		t.Fatalf("err = %v", err)
	}

	streams := map[string]string{}
	for _, line := range col.all() {
		streams[line.Line] = line.Stream
	}

	if streams["out"] != "stdout" || streams["err"] != "stderr" {
		t.Errorf("streams = %v, want out on stdout and err on stderr", streams)
	}
}

func TestStreamServiceLogs_UntilFiltersEachLine(t *testing.T) {
	t.Parallel()

	until := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	stamp := func(offset time.Duration) string { return until.Add(offset).Format(time.RFC3339Nano) }
	details := serviceDetails(testTaskA, testNode)

	// Out of order across tasks: a late line is followed by in-window ones, which must survive.
	body := strings.Join([]string{
		serviceLine(stamp(-3*time.Second), details, "in-1"),
		serviceLine(stamp(5*time.Second), details, "late-1"),
		serviceLine(stamp(-time.Second), details, "in-2"),
		serviceLine(stamp(time.Nanosecond), details, "late-2"),
		serviceLine(stamp(0), details, "in-3"),
	}, "\n") + "\n"

	src := &readerSource{body: staticBody(body)}

	var col collected

	err := runServiceStream(
		t.Context(),
		src,
		newStaticResolver(),
		ServiceLogOptions{Until: until},
		false,
		col.chunk,
	)
	if err != nil {
		t.Fatalf("err = %v", err)
	}

	delivered := col.all()
	got := make([]string, 0, len(delivered))

	for _, line := range delivered {
		got = append(got, line.Line)
	}

	if strings.Join(got, ",") != "in-1,in-2,in-3" {
		t.Errorf("lines = %v, want in-1,in-2,in-3", got)
	}
}

func TestStreamServiceLogs_PastUntilForcesFollowOff(t *testing.T) {
	t.Parallel()

	src := &readerSource{body: staticBody("")}
	opts := ServiceLogOptions{Follow: true, Until: time.Now().Add(-time.Minute)}

	err := runServiceStream(
		t.Context(),
		src,
		newStaticResolver(),
		opts,
		false,
		(&collected{}).chunk,
	)
	if err != nil {
		t.Fatalf("err = %v", err)
	}

	if opened := src.opened(); len(opened) != 1 || opened[0] {
		t.Errorf("opened with follow = %v, want [false]", opened)
	}
}

func TestStreamServiceLogs_FutureUntilKeepsFollow(t *testing.T) {
	t.Parallel()

	src := &readerSource{body: staticBody("")}
	opts := ServiceLogOptions{Follow: true, Until: time.Now().Add(time.Hour)}

	err := runServiceStream(
		t.Context(),
		src,
		newStaticResolver(),
		opts,
		false,
		(&collected{}).chunk,
	)
	if err != nil {
		t.Fatalf("err = %v", err)
	}

	if opened := src.opened(); len(opened) != 1 || !opened[0] {
		t.Errorf("opened with follow = %v, want [true]", opened)
	}
}

func TestStreamServiceLogs_UntilDeadlineReturnsNil(t *testing.T) {
	t.Parallel()

	for _, multiplexed := range []bool{true, false} {
		src := &readerSource{body: blockingBody}
		opts := ServiceLogOptions{Follow: true, Until: time.Now().Add(untilWindow)}

		err := runServiceStream(
			t.Context(),
			src,
			newStaticResolver(),
			opts,
			multiplexed,
			(&collected{}).chunk,
		)
		if err != nil {
			t.Errorf("multiplexed=%t: err = %v, want nil at the until deadline", multiplexed, err)
		}
	}
}

func TestStreamServiceLogs_ParentCancelKeepsItsError(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	src := &readerSource{body: blockingBody}
	opts := ServiceLogOptions{Follow: true, Until: time.Now().Add(time.Hour)}

	done := make(chan error, 1)

	go func() {
		done <- runServiceStream(ctx, src, newStaticResolver(), opts, false, (&collected{}).chunk)
	}()

	cancel()

	err := <-done
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want the parent's context.Canceled", err)
	}
}

// TestStreamServiceLogs_ErrorAtDeadlineIsNotEOF: every error that is not the deadline's own
// cancellation must survive, even when it arrives as the deadline fires -- otherwise a framing
// failure, a driver refusal or a broken resolver would be reported to the browser as a clean end.
func TestStreamServiceLogs_ErrorAtDeadlineIsNotEOF(t *testing.T) {
	t.Parallel()

	good := serviceLine(testStamp, serviceDetails(testTaskA, testNode), "late but in window") + "\n"
	failingResolver := newStaticResolver()
	failingResolver.taskErr = errResolverDown

	cases := map[string]struct {
		body     string
		resolver serviceLogResolver
		want     error
	}{
		"framing": {
			body:     "garbage\n",
			resolver: newStaticResolver(),
			want:     errServiceLogFraming,
		},
		"driver unsupported": {
			body:     daemonLogErrorPrefix + readLogsNotSupportedText + "\n",
			resolver: newStaticResolver(),
			want:     ErrLogDriverUnsupported,
		},
		"resolver": {body: good, resolver: failingResolver, want: errResolverDown},
	}

	for name, tc := range cases {
		src := &readerSource{body: afterDeadlineBody(tc.body)}
		// Until is in the past as far as the line's stamp goes, but the window itself is still
		// open when the stream starts, so the deadline path is the one taken.
		opts := ServiceLogOptions{Follow: true, Until: time.Now().Add(untilWindow)}

		err := runServiceStream(t.Context(), src, tc.resolver, opts, false, (&collected{}).chunk)
		if !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}
}

func TestServiceLogAttributor_ResolvesOncePerTaskAndNode(t *testing.T) {
	t.Parallel()

	resolver := newStaticResolver()
	details := []string{serviceDetails(testTaskA, testNode), serviceDetails(testTaskB, testNode)}

	var body strings.Builder
	for idx := range 3 * logChunkMaxLines {
		body.WriteString(serviceLine(testStamp, details[idx%2], fmt.Sprintf("line %d", idx)) + "\n")
	}

	src := &readerSource{body: staticBody(body.String())}

	var col collected

	err := runServiceStream(t.Context(), src, resolver, ServiceLogOptions{}, false, col.chunk)
	if err != nil {
		t.Fatalf("err = %v", err)
	}

	if col.calls < 2 {
		t.Fatalf("chunkFn called %d times, want several chunks", col.calls)
	}

	for _, line := range col.all() {
		wantSlot := map[string]int{testTaskA: 1, testTaskB: 2}[line.Task]
		if line.Slot != wantSlot || line.Node != "worker-1.example" {
			t.Fatalf("line = %+v, want slot %d on worker-1.example", line, wantSlot)
		}
	}

	resolver.mu.Lock()
	defer resolver.mu.Unlock()

	if resolver.taskCalls[testTaskA] != 1 || resolver.taskCalls[testTaskB] != 1 ||
		resolver.nodeCalls[testNode] != 1 {
		t.Errorf(
			"task calls = %v, node calls = %v, want one each",
			resolver.taskCalls,
			resolver.nodeCalls,
		)
	}
}

func TestServiceLogAttributor_Fallbacks(t *testing.T) {
	t.Parallel()

	const (
		goneTask    = "gggggggggggggggggggggggg1"
		goneNode    = "gggggggggggggggggggggggg2"
		oddHostNode = "oooooooooooooooooooooooo1"
		taskNoNode  = "tttttttttttttttttttttttt1"
		globalTask  = "gggggggggggggggggggggggg3"
		strayNodeID = "ssssssssssssssssssssssss9"
	)

	resolver := newStaticResolver()
	resolver.slots[taskNoNode] = 3
	resolver.taskNodes[taskNoNode] = strayNodeID
	resolver.hosts[strayNodeID] = "from-task"
	resolver.slots[globalTask] = 0
	resolver.taskNodes[globalTask] = testNode
	resolver.hosts[oddHostNode] = "bad host;name"

	attributor := newServiceLogAttributor(resolver)
	lines := []wire.LogLine{
		{Task: goneTask, Node: testNode},      // task gone: keeps its ID, no slot
		{Task: testTaskA, Node: goneNode},     // node gone: node ID stays
		{Task: testTaskA, Node: oddHostNode},  // hostname outside the charset: node ID stays
		{Task: taskNoNode},                    // no node detail: the task's node is used
		{Task: globalTask, Node: testNode},    // global task: no slot
		{Task: "", Node: testNode, Slot: 0},   // a bad task never reached the parser's output
		{Task: goneTask, Node: testNode},      // the negative answer is cached
		{Task: "", Node: "", Line: "no attr"}, // nothing to resolve
	}

	err := attributor.attribute(t.Context(), lines)
	if err != nil {
		t.Fatalf("attribute: %v", err)
	}

	want := []wire.LogLine{
		{Task: goneTask, Node: "worker-1.example"},
		{Task: testTaskA, Slot: 1, Node: goneNode},
		{Task: testTaskA, Slot: 1, Node: oddHostNode},
		{Task: taskNoNode, Slot: 3, Node: "from-task"},
		{Task: globalTask, Node: "worker-1.example"},
		{Node: "worker-1.example"},
		{Task: goneTask, Node: "worker-1.example"},
		{Line: "no attr"},
	}

	for idx := range want {
		if lines[idx] != want[idx] {
			t.Errorf("line %d = %+v, want %+v", idx, lines[idx], want[idx])
		}
	}

	if resolver.taskCalls[goneTask] != 1 {
		t.Errorf(
			"gone task resolved %d times, want its negative answer cached",
			resolver.taskCalls[goneTask],
		)
	}
}

func TestServiceLogAttributor_BadTaskCarriesNoSlot(t *testing.T) {
	t.Parallel()

	resolver := newStaticResolver()
	src := &readerSource{
		body: staticBody(
			serviceLine(testStamp, serviceDetails("NOT-A-TASK", testNode), "x") + "\n",
		),
	}

	var col collected

	err := runServiceStream(t.Context(), src, resolver, ServiceLogOptions{}, false, col.chunk)
	if err != nil {
		t.Fatalf("err = %v", err)
	}

	lines := col.all()
	if len(lines) != 1 || lines[0].Task != "" || lines[0].Slot != 0 {
		t.Errorf("lines = %+v, want no task and no slot", lines)
	}

	if len(resolver.taskCalls) != 0 {
		t.Errorf(
			"resolver asked about %v, want a malformed task never looked up",
			resolver.taskCalls,
		)
	}
}

func TestServiceLogAttributor_LookupFailureEndsStream(t *testing.T) {
	t.Parallel()

	for _, which := range []string{"task", "node"} {
		resolver := newStaticResolver()
		if which == "task" {
			resolver.taskErr = errResolverDown
		} else {
			resolver.nodeErr = errResolverDown
		}

		err := newServiceLogAttributor(
			resolver,
		).attribute(t.Context(), []wire.LogLine{{Task: testTaskA, Node: testNode}})
		if !errors.Is(err, errResolverDown) {
			t.Errorf("%s lookup: err = %v, want errResolverDown", which, err)
		}
	}
}

// TestServiceLineParser_JoinsPartials guards the details token of a long line's continuation
// parts. The daemon splits a line longer than its copy buffer into parts that share one scanned
// line, each with its own "<ts> <details> " prefix; the parser must strip every one of them, not
// just the first, or the continuation's --log-opt values reach the wire in Line.
func TestServiceLineParser_JoinsPartials(t *testing.T) {
	t.Parallel()

	details := serviceDetails(testTaskA, testNode, "API_TOKEN=s3cr3t-value")
	offsetStamp := "2026-03-01T12:00:00.000000000+02:00"

	cases := map[string]struct {
		text string
		want string
	}{
		"two parts": {
			text: serviceLine(
				testStamp,
				details,
				"part1",
			) + serviceLine(
				testStamp,
				details,
				"part2",
			),
			want: "part1part2",
		},
		"three parts": {
			text: serviceLine(testStamp, details, "a ") + serviceLine(testStamp, details, "b ") +
				serviceLine(testStamp, details, "c"),
			want: "a b c",
		},
		"offset stamp": {
			text: serviceLine(testStamp, details, "x") + serviceLine(offsetStamp, details, "y"),
			want: "xy",
		},
		"empty last part": {
			text: serviceLine(testStamp, details, "only") + serviceLine(testStamp, details, ""),
			want: "only",
		},
	}

	for name, tc := range cases {
		line, keep, err := singleLine(serviceLineParser(true, time.Time{}))(tc.text, "stdout")
		if err != nil || !keep {
			t.Fatalf("%s: keep=%t err=%v", name, keep, err)
		}

		if line.Line != tc.want || line.Task != testTaskA || line.TS != testStamp {
			t.Errorf("%s: line = %+v, want %q from %s", name, line, tc.want, testTaskA)
		}

		if strings.Contains(line.Line, "s3cr3t") || strings.Contains(line.Line, "API_TOKEN") {
			t.Errorf("%s: continuation details leaked: %q", name, line.Line)
		}
	}
}

// TestServiceLineParser_OtherTaskAfterPartial guards the interleaving case: the manager merges
// every task's messages as they arrive, so a partial from one task can be followed on the same
// scanned line by another task's message, whose details token carries the same service-level
// --log-opt values. It must be cut off like the first one and become a line of its own.
func TestServiceLineParser_OtherTaskAfterPartial(t *testing.T) {
	t.Parallel()

	detailsA := serviceDetails(testTaskA, testNode, "API_TOKEN=s3cr3t-value")
	detailsB := serviceDetails(testTaskB, testNode, "API_TOKEN=s3cr3t-value")
	laterStamp := "2026-03-01T10:00:01.000000000Z"

	text := serviceLine(
		testStamp,
		detailsA,
		"partA1",
	) + serviceLine(
		testStamp,
		detailsA,
		"partA2",
	) +
		serviceLine(
			laterStamp,
			detailsB,
			"lineB",
		)

	lines, err := serviceLineParser(true, time.Time{})(text, "stdout")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	want := []wire.LogLine{
		{TS: testStamp, Stream: "stdout", Line: "partA1partA2", Task: testTaskA, Node: testNode},
		{TS: laterStamp, Stream: "stdout", Line: "lineB", Task: testTaskB, Node: testNode},
	}

	if len(lines) != len(want) {
		t.Fatalf("lines = %+v, want %+v", lines, want)
	}

	for idx := range want {
		if lines[idx] != want[idx] {
			t.Errorf("line %d = %+v, want %+v", idx, lines[idx], want[idx])
		}

		if strings.Contains(lines[idx].Line, "s3cr3t") ||
			strings.Contains(lines[idx].Line, "swarm") {
			t.Errorf("line %d leaked details: %q", idx, lines[idx].Line)
		}
	}
}

// TestServiceLineParser_OtherTaskOutsideUntil: the embedded message is filtered on its own stamp.
func TestServiceLineParser_OtherTaskOutsideUntil(t *testing.T) {
	t.Parallel()

	until := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	text := serviceLine(testStamp, serviceDetails(testTaskA, testNode), "in") +
		serviceLine("2026-03-01T10:00:05.000000000Z", serviceDetails(testTaskB, testNode), "late")

	lines, err := serviceLineParser(false, until)(text, "stdout")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	if len(lines) != 1 || lines[0].Line != "in" {
		t.Errorf("lines = %+v, want only the in-window line", lines)
	}
}

// TestServiceLineParser_ApplicationTextMentioningTheKey: a Swarm-aware application logging label
// names is not a daemon prefix -- no stamp, or no key=value token -- and is its own text.
func TestServiceLineParser_ApplicationTextMentioningTheKey(t *testing.T) {
	t.Parallel()

	details := serviceDetails(testTaskA, testNode)

	for _, message := range []string{
		"labels: com.docker.swarm.task.id=abc com.docker.swarm.node.id=def",
		"com.docker.swarm.task.id=",
		"filter " + testStamp + " not=a,list com.docker.swarm.task.id=x%zz y",
	} {
		line, keep, err := singleLine(
			serviceLineParser(false, time.Time{}),
		)(
			serviceLine(testStamp, details, message),
			"stdout",
		)
		if err != nil || !keep || line.Line != message {
			t.Errorf(
				"message %q: line = %+v keep=%t err=%v, want it kept whole",
				message,
				line,
				keep,
				err,
			)
		}
	}
}

// TestServiceLineParser_TrailingTokenFailsClosed: a prefix with nothing after its token is not
// something the daemon writes, and it is refused rather than forwarded.
func TestServiceLineParser_TrailingTokenFailsClosed(t *testing.T) {
	t.Parallel()

	details := serviceDetails(testTaskA, testNode, "API_TOKEN=s3cr3t-value")

	lines, err := serviceLineParser(
		true,
		time.Time{},
	)(
		serviceLine(testStamp, details, "part1")+testStamp+" "+details,
		"stdout",
	)
	if !errors.Is(err, errServiceLogFraming) || lines != nil {
		t.Errorf("lines = %+v err = %v, want errServiceLogFraming and no line", lines, err)
	}
}

// TestStreamServiceLogs_MultiplexedFailureEndsQuietStream: after a bad stdout frame on a followed
// stream that then goes quiet, StdCopy sits in Read and never writes to the closed pipe again, so
// the stream has to end on the scanner's error alone.
func TestStreamServiceLogs_MultiplexedFailureEndsQuietStream(t *testing.T) {
	t.Parallel()

	good := serviceLine(testStamp, serviceDetails(testTaskB, testNode), "before") + "\n"
	frames := muxFrames(t, write(toStderr, good), write(toStdout, "garbage\n"))

	src := &readerSource{body: func(context.Context) io.ReadCloser {
		pipeReader, pipeWriter := io.Pipe()

		go func() {
			_, _ = pipeWriter.Write([]byte(frames))
			// Then nothing more, until the reader is closed.
		}()

		return pipeReader
	}}

	var col collected

	done := make(chan error, 1)

	go func() {
		done <- runServiceStream(t.Context(), src, newStaticResolver(), ServiceLogOptions{Follow: true}, true, col.chunk)
	}()

	select {
	case err := <-done:
		if !errors.Is(err, errServiceLogFraming) {
			t.Fatalf("err = %v, want errServiceLogFraming", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stream still open after a framing error on a quiet multiplexed stream")
	}

	for _, line := range col.all() {
		if line.Line != "before" {
			t.Errorf("delivered %+v, want only the line before the failure", line)
		}
	}
}

// ctxResolver fails any lookup made with a finished context, the way a real inspect would.
type ctxResolver struct {
	*staticResolver
}

func (res ctxResolver) ResolveTask(
	ctx context.Context,
	taskID string,
) (slot int, nodeID string, err error) {
	if ctx.Err() != nil {
		return 0, "", fmt.Errorf("inspect task: %w", ctx.Err())
	}

	return res.staticResolver.ResolveTask(ctx, taskID)
}

func (res ctxResolver) NodeHostname(ctx context.Context, nodeID string) (string, error) {
	if ctx.Err() != nil {
		return "", fmt.Errorf("inspect node: %w", ctx.Err())
	}

	return res.staticResolver.NodeHostname(ctx, nodeID)
}

// TestStreamServiceLogs_LinesAtDeadlineStillAttributed: a line read as the until deadline fires is
// in the window and is delivered, so its lookup must not run on the deadline's own context.
func TestStreamServiceLogs_LinesAtDeadlineStillAttributed(t *testing.T) {
	t.Parallel()

	good := serviceLine(testStamp, serviceDetails(testTaskA, testNode), "in window") + "\n"
	src := &readerSource{body: afterDeadlineBody(good)}
	opts := ServiceLogOptions{Follow: true, Until: time.Now().Add(untilWindow)}

	var col collected

	err := runServiceStream(
		t.Context(),
		src,
		ctxResolver{newStaticResolver()},
		opts,
		false,
		col.chunk,
	)
	if err != nil {
		t.Fatalf("err = %v, want nil at the until deadline", err)
	}

	lines := col.all()
	if len(lines) != 1 || lines[0].Slot != 1 || lines[0].Node != "worker-1.example" {
		t.Errorf("lines = %+v, want the line attributed", lines)
	}
}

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
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/agentstate"
	"github.com/leinardi/runhold/internal/config"
)

const retryTestToken = "retry-bootstrap-token"

// recordingSleep stands in for the backoff wait: it records every delay it is asked for and never
// sleeps. onSleep, when set, runs before it returns.
type recordingSleep struct {
	mu      sync.Mutex
	delays  []time.Duration
	onSleep func(call int)
}

func (s *recordingSleep) sleep(ctx context.Context, delay time.Duration) bool {
	s.mu.Lock()
	s.delays = append(s.delays, delay)
	call := len(s.delays)
	s.mu.Unlock()

	if s.onSleep != nil {
		s.onSleep(call)
	}

	return ctx.Err() == nil
}

func (s *recordingSleep) recorded() []time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()

	return slices.Clone(s.delays)
}

func retryCfg(url string) *config.AgentConfig {
	cfg := agentCfg("", false)
	cfg.Controller.URL = url
	cfg.Controller.BootstrapToken = retryTestToken

	return cfg
}

func writeEnrolled(t *testing.T, w http.ResponseWriter) {
	t.Helper()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)

	err := json.NewEncoder(w).Encode(enrollResponseBody{AgentID: "agent-1", AgentToken: "tok-1"})
	if err != nil {
		t.Errorf("encode enroll response: %v", err)
	}
}

// statusSequence answers each request with the next status in order, the last one repeating, and
// counts the requests it saw.
func statusSequence(t *testing.T, statuses ...int) (*httptest.Server, *atomic.Int32) {
	t.Helper()

	var requests atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := int(requests.Add(1)) - 1
		status := statuses[min(n, len(statuses)-1)]

		if status == http.StatusCreated {
			writeEnrolled(t, w)

			return
		}

		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)

	return srv, &requests
}

func policyWith(sleeper *recordingSleep, timeout time.Duration) enrollPolicy {
	return enrollPolicy{attemptTimeout: timeout, sleep: sleeper.sleep}
}

func assertEnrolled(t *testing.T, state *agentstate.State, err error) {
	t.Helper()

	if err != nil {
		t.Fatalf("enroll: %v", err)
	}

	if state.AgentID != "agent-1" || state.Token != "tok-1" {
		t.Fatalf("state = %+v, want {AgentID: agent-1, Token: tok-1}", state)
	}
}

// assertFatal checks an enrollment failure that must not have been retried, and whether its message
// carries the recovery for an enrollment the controller may already have recorded.
func assertFatal(
	t *testing.T,
	err error,
	requests *atomic.Int32,
	sleeper *recordingSleep,
	mayBeRecorded bool,
) {
	t.Helper()

	if err == nil {
		t.Fatal("enroll succeeded, want an error")
	}

	if got := requests.Load(); got != 1 {
		t.Errorf("requests = %d, want exactly 1", got)
	}

	if delays := sleeper.recorded(); len(delays) != 0 {
		t.Errorf("backoff waits = %v, want none: the failure is fatal", delays)
	}

	if got := errors.Is(err, errEnrollOutcomeUnknown); got != mayBeRecorded {
		t.Errorf(
			"error %q names a possibly recorded enrollment = %v, want %v",
			err,
			got,
			mayBeRecorded,
		)
	}

	if mayBeRecorded && !strings.Contains(err.Error(), "revoke this agent") {
		t.Errorf("error %q does not name the recovery", err)
	}

	if strings.Contains(err.Error(), retryTestToken) {
		t.Errorf("error %q carries the bootstrap token", err)
	}
}

// TestEnroll_RetriesWhileTheControllerIsNotListening is the start-order case: the agent comes up
// before the controller, the first dial is refused, and the agent enrolls once the controller
// listens instead of exiting.
func TestEnroll_RetriesWhileTheControllerIsNotListening(t *testing.T) {
	t.Parallel()

	reserved, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	addr := reserved.Addr().String()
	reserved.Close()

	var requests atomic.Int32

	srv := httptest.NewUnstartedServer(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			requests.Add(1)
			writeEnrolled(t, w)
		}),
	)
	t.Cleanup(srv.Close)

	sleeper := &recordingSleep{onSleep: func(call int) {
		if call != 1 {
			return
		}

		listener, listenErr := (&net.ListenConfig{}).Listen(t.Context(), "tcp", addr)
		if listenErr != nil {
			t.Errorf("listen on %s: %v", addr, listenErr)

			return
		}

		srv.Listener.Close()
		srv.Listener = listener
		srv.Start()
	}}

	state, err := enrollWith(
		t.Context(),
		retryCfg("http://"+addr),
		nil,
		nil,
		policyWith(sleeper, time.Second),
	)
	assertEnrolled(t, state, err)

	if delays := sleeper.recorded(); !slices.Equal(delays, []time.Duration{enrollBackoffMin}) {
		t.Errorf("backoff waits = %v, want one of %v", delays, enrollBackoffMin)
	}

	if got := requests.Load(); got != 1 {
		t.Errorf("requests = %d, want 1", got)
	}
}

// TestEnroll_RetriesWhenRateLimited: 429 is the limiter, which answers before the token is checked
// and before anything is written, so it is the one controller answer that is retried.
func TestEnroll_RetriesWhenRateLimited(t *testing.T) {
	t.Parallel()

	srv, requests := statusSequence(t, http.StatusTooManyRequests, http.StatusCreated)
	sleeper := &recordingSleep{}

	state, err := enrollWith(
		t.Context(),
		retryCfg(srv.URL),
		nil,
		nil,
		policyWith(sleeper, time.Second),
	)
	assertEnrolled(t, state, err)

	if got := requests.Load(); got != 2 {
		t.Errorf("requests = %d, want 2", got)
	}
}

// TestEnroll_HonoursRetryAfter: a 429 that names its wait is waited out when that is longer than the
// backoff, never past the backoff's ceiling, and a shorter or missing one leaves the backoff alone.
func TestEnroll_HonoursRetryAfter(t *testing.T) {
	t.Parallel()

	answers := []string{"30", "", "1", "3600", "garbage"}

	var requests atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := int(requests.Add(1)) - 1
		if n >= len(answers) {
			writeEnrolled(t, w)

			return
		}

		if answers[n] != "" {
			w.Header().Set("Retry-After", answers[n])
		}

		w.WriteHeader(http.StatusTooManyRequests)
	}))
	t.Cleanup(srv.Close)

	sleeper := &recordingSleep{}

	state, err := enrollWith(
		t.Context(),
		retryCfg(srv.URL),
		nil,
		nil,
		policyWith(sleeper, time.Second),
	)
	assertEnrolled(t, state, err)

	// 30s over a 1s backoff; no header, the 2s backoff; 1s under the 4s backoff; an hour capped at
	// the 60s ceiling; an unreadable value, the 16s backoff.
	want := []time.Duration{
		30 * time.Second,
		2 * time.Second,
		4 * time.Second,
		enrollBackoffMax,
		16 * time.Second,
	}
	if got := sleeper.recorded(); !slices.Equal(got, want) {
		t.Errorf("waits = %v, want %v", got, want)
	}
}

// TestEnroll_BackoffDoublesToItsCeiling pins the wait sequence: one second, doubling, held at sixty.
func TestEnroll_BackoffDoublesToItsCeiling(t *testing.T) {
	t.Parallel()

	limited := slices.Repeat([]int{http.StatusTooManyRequests}, 8)
	srv, _ := statusSequence(t, append(limited, http.StatusCreated)...)
	sleeper := &recordingSleep{}

	state, err := enrollWith(
		t.Context(),
		retryCfg(srv.URL),
		nil,
		nil,
		policyWith(sleeper, time.Second),
	)
	assertEnrolled(t, state, err)

	want := []time.Duration{
		time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second,
		16 * time.Second, 32 * time.Second, 60 * time.Second, 60 * time.Second,
	}
	if got := sleeper.recorded(); !slices.Equal(got, want) {
		t.Errorf("backoff waits = %v, want %v", got, want)
	}
}

// TestEnroll_ControllerDecisionsAreFatal: every other answer means the controller processed the
// request, so a retry could collide with an enrollment it committed. A 5xx may have come from a
// proxy after the controller did commit, so it carries the recovery; a 4xx is the controller's own
// refusal and does not.
func TestEnroll_ControllerDecisionsAreFatal(t *testing.T) {
	t.Parallel()

	cases := []struct {
		status        int
		mayBeRecorded bool
	}{
		{http.StatusUnauthorized, false},
		{http.StatusForbidden, false},
		{http.StatusConflict, false},
		{http.StatusInternalServerError, true},
		{http.StatusServiceUnavailable, true},
	}

	for _, tc := range cases {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			t.Parallel()

			srv, requests := statusSequence(t, tc.status, http.StatusCreated)
			sleeper := &recordingSleep{}

			_, err := enrollWith(
				t.Context(),
				retryCfg(srv.URL),
				nil,
				nil,
				policyWith(sleeper, time.Second),
			)
			assertFatal(t, err, requests, sleeper, tc.mayBeRecorded)

			if !errors.Is(err, errEnrollRejected) {
				t.Errorf("error %q is not a refusal", err)
			}
		})
	}
}

// TestEnroll_ConnectionClosedWithoutAnAnswerIsFatal: the request was sent, so the controller may
// have committed it before the connection went away.
func TestEnroll_ConnectionClosedWithoutAnAnswerIsFatal(t *testing.T) {
	t.Parallel()

	var requests atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)

		hijacker, ok := w.(http.Hijacker)
		if !ok {
			t.Error("response writer cannot be hijacked")

			return
		}

		conn, _, err := hijacker.Hijack()
		if err != nil {
			t.Errorf("hijack: %v", err)

			return
		}

		conn.Close()
	}))
	t.Cleanup(srv.Close)

	sleeper := &recordingSleep{}

	_, err := enrollWith(t.Context(), retryCfg(srv.URL), nil, nil, policyWith(sleeper, time.Second))
	assertFatal(t, err, &requests, sleeper, true)
}

// TestEnroll_ControllerThatNeverAnswersIsFatal: the attempt is bounded, and a timeout once the
// request was sent is the ambiguous case, so it ends the enrollment instead of hanging or retrying.
func TestEnroll_ControllerThatNeverAnswersIsFatal(t *testing.T) {
	t.Parallel()

	var requests atomic.Int32

	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		requests.Add(1)

		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })

	sleeper := &recordingSleep{}

	_, err := enrollWith(
		t.Context(),
		retryCfg(srv.URL),
		nil,
		nil,
		policyWith(sleeper, 100*time.Millisecond),
	)
	assertFatal(t, err, &requests, sleeper, true)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error %q is not the attempt's timeout", err)
	}
}

// TestEnroll_CancelDuringBackoffReturnsPromptly: shutting the agent down while it waits to retry
// ends the wait at once, through the real backoff sleep rather than the recording stand-in.
func TestEnroll_CancelDuringBackoffReturnsPromptly(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// Canceled after the answer has had time to arrive, so the cancel lands in the wait.
		time.AfterFunc(100*time.Millisecond, cancel)
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	t.Cleanup(srv.Close)

	policy := defaultEnrollPolicy()
	started := time.Now()

	_, err := enrollWith(ctx, retryCfg(srv.URL), nil, nil, policy)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}

	if elapsed := time.Since(started); elapsed >= enrollBackoffMin {
		t.Errorf("returned after %v, want well under the %v backoff", elapsed, enrollBackoffMin)
	}
}

// TestClassifySendError_DialTimeoutRetries: when the attempt's deadline runs out while still
// dialing, http.Transport reports the deadline rather than a dial *net.OpError; with no connection
// ever established it is still the unreachable-controller case and is retried.
func TestClassifySendError_DialTimeoutRetries(t *testing.T) {
	t.Parallel()

	var attemptErr *enrollError

	err := classifySendError(t.Context(), context.DeadlineExceeded, false, false)
	if !errors.As(err, &attemptErr) || !attemptErr.retryable {
		t.Errorf("deadline before connecting: %v, want retryable", err)
	}

	err = classifySendError(t.Context(), context.DeadlineExceeded, true, false)
	if !errors.As(err, &attemptErr) || attemptErr.retryable ||
		errors.Is(err, errEnrollOutcomeUnknown) {
		t.Errorf("deadline during the TLS handshake: %v, want fatal without the recovery", err)
	}

	err = classifySendError(t.Context(), context.DeadlineExceeded, true, true)
	if !errors.As(err, &attemptErr) || attemptErr.retryable ||
		!errors.Is(err, errEnrollOutcomeUnknown) {
		t.Errorf(
			"deadline after the request was handed over: %v, want fatal with the recovery",
			err,
		)
	}
}

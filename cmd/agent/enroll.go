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
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptrace"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/leinardi/runhold/internal/agentstate"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/retryafter"
)

const (
	// The same backoff the WebSocket transport reconnects with, so an agent started before its
	// controller waits for it the same way whether it is enrolled yet or not.
	enrollBackoffMin = 1 * time.Second
	enrollBackoffMax = 60 * time.Second

	// Without a bound, a peer that accepts the connection and never answers would hold a fresh
	// agent forever, with neither a retry nor an error to show for it.
	enrollAttemptTimeout = 30 * time.Second
)

var (
	errEnrollRateLimited = errors.New("the controller rate-limited this enrollment")
	errEnrollRejected    = errors.New("the controller refused this enrollment")
	errEnrollNotSent     = errors.New("the enrollment request never reached the controller")

	// Enrollment is not idempotent: a hostname enrolls once, so a retry after the controller
	// committed the first attempt is answered 409 and the agent is left with no token. Every error
	// that cannot rule that out says so, with the way out.
	errEnrollOutcomeUnknown = errors.New(
		"the controller may have recorded this enrollment; revoke this agent in the controller, then restart it",
	)
)

// enrollError is one failed enrollment attempt. retryable is true only when the failure proves the
// controller never processed the request, which is the only case in which trying again cannot
// collide with an enrollment it already committed.
type enrollError struct {
	err       error
	retryable bool
	// retryAfter is the wait the controller asked for with a 429, zero when it named none.
	retryAfter time.Duration
}

func (e *enrollError) Error() string { return e.err.Error() }

func (e *enrollError) Unwrap() error { return e.err }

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

// enrollPolicy is how long one attempt may take and how the wait between attempts is spent; tests
// shorten the first and replace the second so nothing sleeps.
type enrollPolicy struct {
	attemptTimeout time.Duration
	sleep          func(ctx context.Context, delay time.Duration) bool
}

func defaultEnrollPolicy() enrollPolicy {
	return enrollPolicy{attemptTimeout: enrollAttemptTimeout, sleep: sleepCtx}
}

// enrollAttempt is everything one POST /api/agents/enroll needs, built once and sent as often as
// the controller proves it never saw the previous one.
type enrollAttempt struct {
	client  *http.Client
	url     string
	token   string
	body    []byte
	timeout time.Duration
}

func enroll(
	ctx context.Context,
	cfg *config.AgentConfig,
	info *dockerclient.EngineInfo,
	tlsCfg *tls.Config,
) (*agentstate.State, error) {
	return enrollWith(ctx, cfg, info, tlsCfg, defaultEnrollPolicy())
}

func enrollWith(
	ctx context.Context,
	cfg *config.AgentConfig,
	info *dockerclient.EngineInfo,
	tlsCfg *tls.Config,
	policy enrollPolicy,
) (*agentstate.State, error) {
	bodyJSON, err := json.Marshal(enrollBody(info))
	if err != nil {
		return nil, fmt.Errorf("marshal enroll request: %w", err)
	}

	httpBase := strings.NewReplacer("ws://", "http://", "wss://", "https://").
		Replace(cfg.Controller.URL)

	// Reuse the same controller.tls settings the WebSocket dial uses (buildTLSConfig), not
	// http.DefaultClient -- otherwise a controller.tls.ca_file/skip_verify config that lets the
	// agent trust the controller's private/self-signed cert only ever applies after enrollment,
	// and a fresh agent's enroll request fails cert verification against the same controller.
	// Keep-alives are off so every attempt dials its own connection: whether a connection was
	// established is what separates a retryable failure from an ambiguous one, and a pooled
	// connection would blur that.
	transport := &http.Transport{TLSClientConfig: tlsCfg, DisableKeepAlives: true}
	defer transport.CloseIdleConnections()

	attempt := &enrollAttempt{
		client:  &http.Client{Transport: transport},
		url:     httpBase + "/api/agents/enroll",
		token:   cfg.Controller.BootstrapToken,
		body:    bodyJSON,
		timeout: policy.attemptTimeout,
	}

	state, err := retryEnroll(ctx, attempt.send, policy.sleep)
	if err != nil {
		return nil, err
	}

	logger.L().Info("enrolled with controller")

	return state, nil
}

func enrollBody(info *dockerclient.EngineInfo) enrollRequestBody {
	if info == nil {
		hostname, _ := os.Hostname()

		return enrollRequestBody{Hostname: hostname, SwarmRole: "none"}
	}

	return enrollRequestBody{
		Hostname:      info.Hostname,
		OS:            info.OS,
		Arch:          info.Arch,
		EngineVersion: info.EngineVersion,
		SwarmRole:     info.SwarmRole,
	}
}

// retryEnroll runs send until it succeeds, fails in a way that is not provably unprocessed, or ctx
// ends. The wait doubles from enrollBackoffMin to enrollBackoffMax; a longer Retry-After from the
// controller's limiter is waited out instead, still capped at enrollBackoffMax, because a retry the
// limiter has said it will refuse only spends the next token sooner.
func retryEnroll(
	ctx context.Context,
	send func(ctx context.Context) (*agentstate.State, error),
	sleep func(ctx context.Context, delay time.Duration) bool,
) (*agentstate.State, error) {
	backoff := enrollBackoffMin

	for {
		state, err := send(ctx)
		if err == nil {
			return state, nil
		}

		var attemptErr *enrollError
		if ctx.Err() != nil || !errors.As(err, &attemptErr) || !attemptErr.retryable {
			return nil, err
		}

		delay := max(backoff, min(attemptErr.retryAfter, enrollBackoffMax))

		logger.L().Warn("enrollment did not reach the controller; retrying",
			slog.String("err", err.Error()),
			slog.Duration("retry_in", delay),
		)

		if !sleep(ctx, delay) {
			return nil, fmt.Errorf(
				"enrollment abandoned while waiting to retry: %w",
				context.Cause(ctx),
			)
		}

		backoff = min(backoff*2, enrollBackoffMax)
	}
}

// send makes one enrollment attempt and classifies its failure. The bootstrap token travels only in
// the Authorization header: no error built here quotes the request's headers, and the response body
// is decoded only on success.
func (a *enrollAttempt) send(ctx context.Context) (*agentstate.State, error) {
	attemptCtx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()

	// connected is set once the TCP connection is up, before any TLS handshake; handedOver once the
	// connection, handshake done, is given the request to write. Until the first nothing reached the
	// controller at all, and until the second no byte of the request did.
	var connected, handedOver atomic.Bool

	trace := &httptrace.ClientTrace{
		ConnectDone: func(_, _ string, err error) {
			if err == nil {
				connected.Store(true)
			}
		},
		GotConn: func(httptrace.GotConnInfo) { handedOver.Store(true) },
	}

	req, err := http.NewRequestWithContext(
		httptrace.WithClientTrace(attemptCtx, trace),
		http.MethodPost,
		a.url,
		bytes.NewReader(a.body),
	)
	if err != nil {
		return nil, fmt.Errorf("create enroll request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.token)

	resp, err := a.client.Do(req)
	if err != nil {
		return nil, classifySendError(ctx, err, connected.Load(), handedOver.Load())
	}

	defer resp.Body.Close()

	return decodeEnrollResponse(resp)
}

// classifySendError decides whether a transport failure can be retried. Only a connection that was
// never established proves the controller saw nothing: a dial error (refused, unreachable, DNS), or
// the attempt's own deadline running out before any connection existed. Everything else is fatal:
// a failure before the request was handed to the connection -- the TLS handshake -- plainly, and
// one after it -- a reset, or a timeout waiting for the answer -- with the recovery, because the
// controller may have committed the enrollment before the answer was lost.
func classifySendError(parent context.Context, err error, connected, handedOver bool) error {
	if parent.Err() != nil {
		return fmt.Errorf("enroll request: %w", err)
	}

	var opErr *net.OpError

	dialFailed := errors.As(err, &opErr) && opErr.Op == "dial"
	dialTimedOut := !connected && errors.Is(err, context.DeadlineExceeded)

	switch {
	case dialFailed || dialTimedOut:
		return &enrollError{
			err:       fmt.Errorf("enroll request: %w: %w", errEnrollNotSent, err),
			retryable: true,
		}
	case !handedOver:
		return &enrollError{err: fmt.Errorf("enroll request: %w", err)}
	default:
		return &enrollError{err: fmt.Errorf("enroll request: %w: %w", err, errEnrollOutcomeUnknown)}
	}
}

// decodeEnrollResponse reads the controller's answer. 429 is the rate limiter, which runs before the
// bootstrap token is checked and before anything is written, so it alone is retried. A 5xx may come
// from a proxy in front of a controller that did commit, so it carries the recovery; a 4xx is a
// decision the controller made and restarting will not change.
func decodeEnrollResponse(resp *http.Response) (*agentstate.State, error) {
	switch {
	case resp.StatusCode == http.StatusCreated:
		var result enrollResponseBody

		err := json.NewDecoder(resp.Body).Decode(&result)
		if err != nil {
			return nil, &enrollError{
				err: fmt.Errorf("decode enroll response: %w: %w", err, errEnrollOutcomeUnknown),
			}
		}

		return &agentstate.State{AgentID: result.AgentID, Token: result.AgentToken}, nil
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, &enrollError{
			err:        fmt.Errorf("%w (HTTP %d)", errEnrollRateLimited, resp.StatusCode),
			retryable:  true,
			retryAfter: retryafter.Parse(resp.Header.Get(retryafter.Header), time.Now()),
		}
	case resp.StatusCode >= http.StatusInternalServerError:
		return nil, &enrollError{
			err: fmt.Errorf(
				"%w (HTTP %d): %w",
				errEnrollRejected,
				resp.StatusCode,
				errEnrollOutcomeUnknown,
			),
		}
	default:
		return nil, &enrollError{
			err: fmt.Errorf("%w (HTTP %d)", errEnrollRejected, resp.StatusCode),
		}
	}
}

func sleepCtx(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

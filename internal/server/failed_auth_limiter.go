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

package server

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/leinardi/runhold/internal/auth/admission"
	"github.com/leinardi/runhold/internal/clientip"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/ratelimit"
)

// Failed-authentication limits per client key: a burst of ten failures, then one every six
// seconds, so a password guesser gets ten tries a minute and an operator who mistypes a few times
// is never held up. A success gives its reservation back, so only failures spend. At most 4096
// clients are tracked at once.
const (
	failedAuthBurst   = 10
	failedAuthRefill  = 6 * time.Second
	failedAuthMaxKeys = 4096
)

// failedAuthMaxInFlight bounds concurrent expensive comparisons across every client. A guesser
// spraying source addresses gets a fresh bucket per address, so the per-key limit alone does not
// bound the CPU bcrypt can be made to burn; this does. Four comparisons at bcrypt's cost run in
// well under a second, and a client that finds the bound full is told to retry after
// failedAuthBusyRetryAfter.
const (
	failedAuthMaxInFlight    = 4
	failedAuthBusyRetryAfter = time.Second
)

// Failure logging per client key: three lines, then one a minute. A guesser cannot flood the log,
// and an operator still sees that it is happening and from where.
const (
	failedAuthLogBurst  = 3
	failedAuthLogRefill = time.Minute
)

// failedAuthLimiter is the admission.Gate in front of the local-admin and API-token checks. The
// client is the immediate peer, or the forwarded client only when the peer is a trusted proxy, so a
// spoofed X-Forwarded-For from anyone else cannot pick its own bucket; IPv6 clients count per /64.
type failedAuthLimiter struct {
	clients  *clientip.Resolver
	limiter  *ratelimit.Limiter
	logs     *ratelimit.Limiter
	inFlight chan struct{}
}

func newFailedAuthLimiter(clients *clientip.Resolver) *failedAuthLimiter {
	return newFailedAuthLimiterWithConfig(clients, ratelimit.Config{
		Burst:   failedAuthBurst,
		Refill:  failedAuthRefill,
		MaxKeys: failedAuthMaxKeys,
	}, failedAuthMaxInFlight)
}

func newFailedAuthLimiterWithConfig(
	clients *clientip.Resolver,
	cfg ratelimit.Config,
	maxInFlight int,
) *failedAuthLimiter {
	return &failedAuthLimiter{
		clients: clients,
		limiter: ratelimit.New(cfg),
		logs: ratelimit.New(ratelimit.Config{
			Burst:   failedAuthLogBurst,
			Refill:  failedAuthLogRefill,
			MaxKeys: cfg.MaxKeys,
			Now:     cfg.Now,
		}),
		inFlight: make(chan struct{}, maxInFlight),
	}
}

// Admit implements admission.Gate. The client's token is taken before anything is compared, so
// concurrent attempts from one client admit at most Burst comparisons however they interleave; an
// expensive one then needs a free slot in the global bound, and gives its token back when there
// is none, since it was refused for the process's sake rather than its own.
func (lim *failedAuthLimiter) Admit(
	req *http.Request,
	mode string,
	cost admission.Cost,
) (*admission.Attempt, *admission.Refusal) {
	key := lim.Client(req)

	reservation, ok := lim.limiter.Reserve(key)
	if !ok {
		lim.logFailure(req, mode, key, admission.ReasonThrottled)

		return nil, &admission.Refusal{
			Reason:     admission.ReasonThrottled,
			RetryAfter: lim.limiter.RetryAfter(),
		}
	}

	slot := false

	if cost == admission.Expensive {
		select {
		case lim.inFlight <- struct{}{}:
			slot = true
		default:
			reservation.Refund()
			lim.logFailure(req, mode, key, admission.ReasonBusy)

			return nil, &admission.Refusal{
				Reason:     admission.ReasonBusy,
				RetryAfter: failedAuthBusyRetryAfter,
			}
		}
	}

	release := func() {
		if slot {
			<-lim.inFlight
		}
	}

	return admission.NewAttempt(
		func() {
			release()
			reservation.Refund()
		},
		func(reason admission.Reason) {
			release()
			lim.logFailure(req, mode, key, reason)
		},
	), nil
}

// Client implements admission.Gate.
func (lim *failedAuthLimiter) Client(req *http.Request) string {
	key, ok := lim.clients.LimitKey(req)
	if !ok {
		return unknownClientKey
	}

	return key
}

// logFailure writes the failure's Warn, at most failedAuthLogBurst a minute per client. It names
// the client, the route and why, and nothing about the credential: never the username, the
// password or the token.
func (lim *failedAuthLimiter) logFailure(
	req *http.Request,
	mode, key string,
	reason admission.Reason,
) {
	if !lim.logs.Allow(key) {
		return
	}

	logger.L().Warn("authentication failed",
		slog.String("mode", mode),
		slog.String("client", key),
		slog.String("method", req.Method),
		slog.String("path", req.URL.Path),
		slog.String("reason", string(reason)),
	)
}

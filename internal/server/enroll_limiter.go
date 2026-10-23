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
	"net/http"
	"time"

	"github.com/leinardi/runhold/internal/clientip"
	"github.com/leinardi/runhold/internal/ratelimit"
)

// Enrollment rate limit per client key: a burst of ten attempts, then one every 30 seconds. A host
// that enrolls once needs one; a fleet behind one NAT or proxy gets headroom; a bootstrap-token
// guesser gets two tries a minute. At most 4096 clients are tracked at once.
const (
	enrollBurst   = 10
	enrollRefill  = 30 * time.Second
	enrollMaxKeys = 4096
)

// enrollLimiter throttles POST /api/agents/enroll per client. The client is the immediate peer, or
// the forwarded client only when the peer is a trusted proxy (server.trusted_proxies), so a
// spoofed X-Forwarded-For from anyone else cannot pick its own bucket; IPv6 clients count per /64.
type enrollLimiter struct {
	clients *clientip.Resolver
	limiter *ratelimit.Limiter
}

func newEnrollLimiter(clients *clientip.Resolver) *enrollLimiter {
	return newEnrollLimiterWithConfig(clients, ratelimit.Config{
		Burst:   enrollBurst,
		Refill:  enrollRefill,
		MaxKeys: enrollMaxKeys,
	})
}

func newEnrollLimiterWithConfig(clients *clientip.Resolver, cfg ratelimit.Config) *enrollLimiter {
	return &enrollLimiter{clients: clients, limiter: ratelimit.New(cfg)}
}

// unknownClientKey is the one bucket every request whose client address cannot be parsed shares:
// such requests are throttled together rather than let through unthrottled.
const unknownClientKey = "unknown"

// AllowEnroll implements agents.EnrollLimiter.
func (lim *enrollLimiter) AllowEnroll(req *http.Request) bool {
	key, ok := lim.clients.LimitKey(req)
	if !ok {
		key = unknownClientKey
	}

	return lim.limiter.Allow(key)
}

// RetryAfter implements agents.EnrollLimiter: the refill interval, which is how long an empty
// bucket takes to earn the next attempt.
func (lim *enrollLimiter) RetryAfter() time.Duration {
	return lim.limiter.RetryAfter()
}

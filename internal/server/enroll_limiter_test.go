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
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/clientip"
	"github.com/leinardi/runhold/internal/ratelimit"
)

func enrollRequest(remoteAddr, forwardedFor string) *http.Request {
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodPost,
		"/api/agents/enroll",
		http.NoBody,
	)
	req.RemoteAddr = remoteAddr

	if forwardedFor != "" {
		req.Header.Set(clientip.ForwardedForHeader, forwardedFor)
	}

	return req
}

// newTestEnrollLimiter allows one attempt per client and never refills within a test.
func newTestEnrollLimiter(trusted ...string) *enrollLimiter {
	prefixes := make([]netip.Prefix, 0, len(trusted))
	for _, cidr := range trusted {
		prefixes = append(prefixes, netip.MustParsePrefix(cidr))
	}

	return newEnrollLimiterWithConfig(clientip.New(prefixes), ratelimit.Config{
		Burst: 1, Refill: time.Hour, MaxKeys: 8,
	})
}

func TestEnrollLimiter_SpoofedForwardedHeaderFromUntrustedPeer(t *testing.T) {
	t.Parallel()

	lim := newTestEnrollLimiter("10.0.0.0/24")

	if !lim.AllowEnroll(enrollRequest("198.51.100.7:1000", "203.0.113.1")) {
		t.Fatal("first attempt refused")
	}

	// A different claimed client from the same untrusted peer is still that peer.
	if lim.AllowEnroll(enrollRequest("198.51.100.7:1001", "203.0.113.2")) {
		t.Error("a spoofed X-Forwarded-For bought an untrusted peer a fresh bucket")
	}
}

func TestEnrollLimiter_SharedTrustedProxy(t *testing.T) {
	t.Parallel()

	lim := newTestEnrollLimiter("10.0.0.0/24")

	if !lim.AllowEnroll(enrollRequest("10.0.0.2:1000", "203.0.113.1")) {
		t.Fatal("first client behind the proxy refused")
	}

	// Behind a trusted proxy each forwarded client has its own bucket, so one client cannot
	// exhaust the proxy for everyone...
	if !lim.AllowEnroll(enrollRequest("10.0.0.2:1001", "203.0.113.2")) {
		t.Error("a second client behind the same proxy was throttled by the first")
	}

	// ...and the same client is counted as itself however it reaches the proxy.
	if lim.AllowEnroll(enrollRequest("10.0.0.2:1002", "203.0.113.1")) {
		t.Error("the first client was not throttled on its second attempt")
	}
}

func TestEnrollLimiter_IPv6CountedPerSlash64(t *testing.T) {
	t.Parallel()

	lim := newTestEnrollLimiter()

	if !lim.AllowEnroll(enrollRequest("[2001:db8:1:2::1]:1000", "")) {
		t.Fatal("first attempt refused")
	}

	if lim.AllowEnroll(enrollRequest("[2001:db8:1:2:ffff::9]:1000", "")) {
		t.Error("another address in the same /64 got a fresh bucket")
	}

	if !lim.AllowEnroll(enrollRequest("[2001:db8:1:3::1]:1000", "")) {
		t.Error("a different /64 was throttled")
	}
}

func TestEnrollLimiter_Eviction(t *testing.T) {
	t.Parallel()

	lim := newTestEnrollLimiter()

	for i := range 64 {
		lim.AllowEnroll(
			enrollRequest(netip.AddrFrom4([4]byte{192, 0, 2, byte(i)}).String()+":1000", ""),
		)
	}

	if got := lim.limiter.Len(); got > 8 {
		t.Errorf("tracking %d clients, want at most MaxKeys 8", got)
	}
}

func TestEnrollLimiter_UnparseablePeerSharesOneBucket(t *testing.T) {
	t.Parallel()

	lim := newTestEnrollLimiter()

	if !lim.AllowEnroll(enrollRequest("garbage", "")) {
		t.Fatal("first attempt refused")
	}

	if lim.AllowEnroll(enrollRequest("more-garbage", "")) {
		t.Error("an unparseable peer escaped the shared bucket")
	}
}

// A throttled enrollment is told to wait one refill interval: that is when its bucket has the next
// token.
func TestEnrollLimiter_RetryAfterIsTheRefill(t *testing.T) {
	t.Parallel()

	if got := newTestEnrollLimiter().RetryAfter(); got != time.Hour {
		t.Errorf("RetryAfter = %v, want the 1h refill", got)
	}

	if got := newEnrollLimiter(clientip.New(nil)).RetryAfter(); got != enrollRefill {
		t.Errorf("default RetryAfter = %v, want %v", got, enrollRefill)
	}
}

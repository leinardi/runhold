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
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/leinardi/runhold/internal/auth/admission"
	"github.com/leinardi/runhold/internal/auth/localadmin"
	"github.com/leinardi/runhold/internal/clientip"
	"github.com/leinardi/runhold/internal/logtest"
	"github.com/leinardi/runhold/internal/ratelimit"
	"github.com/leinardi/runhold/internal/testsync"
)

// newTestFailedAuthLimiter never refills within a test.
func newTestFailedAuthLimiter(
	burst, maxKeys, maxInFlight int,
	trusted ...string,
) *failedAuthLimiter {
	prefixes := make([]netip.Prefix, 0, len(trusted))
	for _, cidr := range trusted {
		prefixes = append(prefixes, netip.MustParsePrefix(cidr))
	}

	return newFailedAuthLimiterWithConfig(clientip.New(prefixes), ratelimit.Config{
		Burst: burst, Refill: time.Hour, MaxKeys: maxKeys,
	}, maxInFlight)
}

func authRequest(remoteAddr, forwardedFor string) *http.Request {
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/me",
		http.NoBody,
	)
	req.RemoteAddr = remoteAddr

	if forwardedFor != "" {
		req.Header.Set(clientip.ForwardedForHeader, forwardedFor)
	}

	return req
}

// failOnce admits one attempt and fails it, reporting whether it was admitted.
func failOnce(lim *failedAuthLimiter, req *http.Request) bool {
	attempt, refusal := lim.Admit(req, "local_admin", admission.Expensive)
	if refusal != nil {
		return false
	}

	attempt.Failed(admission.ReasonBadPassword)

	return true
}

func TestFailedAuthLimiter_SpoofedForwardedHeaderFromUntrustedPeer(t *testing.T) {
	t.Parallel()

	lim := newTestFailedAuthLimiter(1, 8, 4, "10.0.0.0/24")

	if !failOnce(lim, authRequest("198.51.100.7:1000", "203.0.113.1")) {
		t.Fatal("first attempt refused")
	}

	// A different claimed client from the same untrusted peer is still that peer.
	_, refusal := lim.Admit(
		authRequest("198.51.100.7:1001", "203.0.113.2"),
		"local_admin",
		admission.Expensive,
	)
	if refusal == nil || refusal.Reason != admission.ReasonThrottled {
		t.Errorf(
			"a spoofed X-Forwarded-For bought an untrusted peer a fresh bucket: refusal %+v",
			refusal,
		)
	}
}

func TestFailedAuthLimiter_EvictsKeys(t *testing.T) {
	t.Parallel()

	lim := newTestFailedAuthLimiter(1, 2, 4)

	for idx := range 5 {
		failOnce(lim, authRequest(fmt.Sprintf("198.51.100.%d:1000", idx+1), ""))
	}

	if got := lim.limiter.Len(); got > 2 {
		t.Errorf("tracking %d clients, want at most MaxKeys (2)", got)
	}
}

// Only failures spend: a success gives its reservation back, so a client that authenticates is
// never throttled by its own successes.
func TestFailedAuthLimiter_SuccessRefunds(t *testing.T) {
	t.Parallel()

	lim := newTestFailedAuthLimiter(1, 8, 4)
	req := authRequest("198.51.100.7:1000", "")

	for range 3 {
		attempt, refusal := lim.Admit(req, "local_admin", admission.Expensive)
		if refusal != nil {
			t.Fatalf("refused after successes: %+v", refusal)
		}

		attempt.Succeeded()
	}
}

// A full global bound refuses an expensive attempt as busy and refunds its client's token; a cheap
// attempt takes no slot.
func TestFailedAuthLimiter_GlobalBound(t *testing.T) {
	t.Parallel()

	lim := newTestFailedAuthLimiter(1, 8, 1)

	held, refusal := lim.Admit(
		authRequest("198.51.100.1:1000", ""),
		"local_admin",
		admission.Expensive,
	)
	if refusal != nil {
		t.Fatalf("first attempt refused: %+v", refusal)
	}

	other := authRequest("198.51.100.2:1000", "")

	_, refusal = lim.Admit(other, "local_admin", admission.Expensive)
	if refusal == nil || refusal.Reason != admission.ReasonBusy ||
		refusal.RetryAfter != failedAuthBusyRetryAfter {
		t.Fatalf("an attempt past the global bound: refusal %+v, want busy", refusal)
	}

	// The busy refusal gave the token back, so the same client's only token is still there.
	cheap, refusal := lim.Admit(other, "api_tokens", admission.Cheap)
	if refusal != nil {
		t.Fatalf("a cheap attempt was refused while the bound was full: %+v", refusal)
	}

	cheap.Failed(admission.ReasonUnknownToken)
	held.Failed(admission.ReasonBadPassword)

	if !failOnce(lim, authRequest("198.51.100.3:1000", "")) {
		t.Error("the slot was not released when the attempt ended")
	}
}

func writeAdminHash(t *testing.T) string {
	t.Helper()

	hash, err := bcrypt.GenerateFromPassword([]byte("hunter2"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("bcrypt: %v", err)
	}

	path := filepath.Join(t.TempDir(), "password.hash")

	err = os.WriteFile(path, hash, 0o600)
	if err != nil {
		t.Fatalf("write hash file: %v", err)
	}

	return path
}

// QA-21: concurrent invalid credentials on one client, released together, cost at most Burst
// comparisons; the rest are answered 429 without one. Check-then-spend would compare them all.
func TestFailedAuth_ConcurrentGuessesOnOneKeyCompareAtMostBurst(t *testing.T) {
	t.Parallel()

	const (
		burst   = 3
		callers = 50
	)

	var compares atomic.Int32

	handler := localadmin.Middleware(localadmin.Config{
		PasswordFile: writeAdminHash(t),
		Gate:         newTestFailedAuthLimiter(burst, 8, callers),
		Compare: func([]byte, []byte) error {
			compares.Add(1)

			return bcrypt.ErrMismatchedHashAndPassword
		},
	})(http.NotFoundHandler())

	statuses := guessConcurrently(handler, callers, func(int) string { return "198.51.100.7:1000" })

	if got := compares.Load(); got > burst {
		t.Errorf("%d comparisons ran for one client, want at most %d", got, burst)
	}

	if statuses[http.StatusUnauthorized] != int(compares.Load()) ||
		statuses[http.StatusTooManyRequests] != callers-int(compares.Load()) {
		t.Errorf("statuses %v: want one 401 per comparison and 429 for the rest", statuses)
	}
}

// QA-21: a guesser spraying source addresses gets a fresh bucket per address, so the global bound
// is what caps concurrent bcrypt work: with every comparison held open, no more than the bound run
// at once, and the rest are answered 429 without one.
func TestFailedAuth_SprayedKeysNeverExceedTheGlobalBound(t *testing.T) {
	t.Parallel()

	const (
		bound   = 4
		callers = 40
	)

	var (
		active, peak, returned atomic.Int32
		release                = make(chan struct{})
	)

	handler := localadmin.Middleware(localadmin.Config{
		PasswordFile: writeAdminHash(t),
		Gate:         newTestFailedAuthLimiter(10, callers, bound),
		Compare: func([]byte, []byte) error {
			now := active.Add(1)

			for {
				seen := peak.Load()
				if now <= seen || peak.CompareAndSwap(seen, now) {
					break
				}
			}

			<-release
			active.Add(-1)

			return bcrypt.ErrMismatchedHashAndPassword
		},
	})(http.NotFoundHandler())

	done := make(chan map[int]int)

	go func() {
		done <- guessConcurrentlyCounting(handler, callers, func(idx int) string {
			return fmt.Sprintf("198.51.%d.%d:1000", idx/250, idx%250+1)
		}, &returned)
	}()

	testsync.WaitFor(
		t,
		10*time.Second,
		"every guess to be refused or held in a comparison",
		func() bool {
			return returned.Load()+active.Load() == callers
		},
	)

	if got := peak.Load(); got > bound {
		t.Errorf("%d comparisons ran at once across sprayed keys, want at most %d", got, bound)
	}

	close(release)

	statuses := <-done
	if statuses[http.StatusTooManyRequests] != callers-int(peak.Load()) {
		t.Errorf("statuses %v: want 429 for every guess past the bound", statuses)
	}
}

func guessConcurrently(handler http.Handler, callers int, peer func(int) string) map[int]int {
	var returned atomic.Int32

	return guessConcurrentlyCounting(handler, callers, peer, &returned)
}

// guessConcurrentlyCounting sends callers wrong passwords at once, released by one gate, and
// counts the answers by status; returned counts the requests answered so far.
func guessConcurrentlyCounting(
	handler http.Handler,
	callers int,
	peer func(int) string,
	returned *atomic.Int32,
) map[int]int {
	var (
		wait     sync.WaitGroup
		mu       sync.Mutex
		statuses = map[int]int{}
	)

	gate := make(chan struct{})

	for idx := range callers {
		wait.Go(func() {
			req := authRequest(peer(idx), "")
			// Each guess is distinct: identical concurrent requests share one comparison.
			req.SetBasicAuth("admin", fmt.Sprintf("guess-%d", idx))

			<-gate

			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			mu.Lock()
			statuses[rec.Code]++
			mu.Unlock()

			if rec.Code != http.StatusUnauthorized {
				returned.Add(1)
			}
		})
	}

	close(gate)
	wait.Wait()

	return statuses
}

// The console's polling never reaches the limiter: once a client has proved the password, its
// requests are served from the verified cache even after its failure budget is spent.
func TestFailedAuth_VerifiedPasswordIsServedWhileItsKeyIsExhausted(t *testing.T) {
	t.Parallel()

	var compares atomic.Int32

	handler := localadmin.Middleware(localadmin.Config{
		PasswordFile: writeAdminHash(t),
		Gate:         newTestFailedAuthLimiter(2, 8, 4),
		Compare: func(hash, password []byte) error {
			compares.Add(1)

			return bcrypt.CompareHashAndPassword(hash, password)
		},
	})(http.HandlerFunc(func(resp http.ResponseWriter, _ *http.Request) {
		resp.WriteHeader(http.StatusOK)
	}))

	send := func(password string) int {
		req := authRequest("198.51.100.7:1000", "")
		req.SetBasicAuth("admin", password)

		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		return rec.Code
	}

	if code := send("hunter2"); code != http.StatusOK {
		t.Fatalf("first login: got %d, want 200", code)
	}

	for range 2 {
		send("typo")
	}

	if code := send("typo"); code != http.StatusTooManyRequests {
		t.Fatalf("the key is not exhausted: got %d, want 429", code)
	}

	for range 10 {
		if code := send("hunter2"); code != http.StatusOK {
			t.Fatalf("a poll with the verified password: got %d, want 200", code)
		}
	}

	if got := compares.Load(); got != 3 {
		t.Errorf("bcrypt ran %d times, want 3 (one login, two typos)", got)
	}
}

// A failure is logged with mode, client, method, path and reason, at most failedAuthLogBurst
// times per client, and never with the credential. Not parallel: it captures the global logger.
func TestFailedAuthLimiter_LogsFailuresWithoutTheCredential(t *testing.T) {
	capture := logtest.Install(t)

	handler := localadmin.Middleware(localadmin.Config{
		PasswordFile: writeAdminHash(t),
		Gate:         newTestFailedAuthLimiter(2, 8, 4),
	})(http.NotFoundHandler())

	for range 6 {
		req := authRequest("198.51.100.7:1000", "")
		req.SetBasicAuth("operator", "s3cret-guess")
		handler.ServeHTTP(httptest.NewRecorder(), req)
	}

	lines := capture.Lines()
	if len(lines) != failedAuthLogBurst {
		t.Fatalf(
			"logged %d lines for one client, want %d: %q",
			len(lines),
			failedAuthLogBurst,
			lines,
		)
	}

	wantFirst := "authentication failed mode=local_admin client=198.51.100.7 method=GET path=/api/me reason=bad_password"
	if lines[0] != wantFirst {
		t.Errorf("first line = %q, want %q", lines[0], wantFirst)
	}

	if !strings.HasSuffix(lines[2], "reason=throttled") {
		t.Errorf("third line = %q, want the throttled refusal", lines[2])
	}

	for _, line := range lines {
		if strings.Contains(line, "operator") || strings.Contains(line, "s3cret") {
			t.Errorf("a failure log names the credential: %q", line)
		}
	}
}

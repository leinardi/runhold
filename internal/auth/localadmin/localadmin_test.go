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

package localadmin_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/leinardi/runhold/internal/auth/admission"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/auth/localadmin"
)

const realm = `Basic realm="runhold"`

func writeHashFile(t *testing.T) string {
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

// fakeGate admits until refuse is set, and records what it was asked and told.
type fakeGate struct {
	refuse atomic.Bool

	mu        sync.Mutex
	admits    int
	costs     []admission.Cost
	successes int
	failures  []admission.Reason
}

func (gate *fakeGate) Admit(
	_ *http.Request,
	mode string,
	cost admission.Cost,
) (*admission.Attempt, *admission.Refusal) {
	gate.mu.Lock()
	defer gate.mu.Unlock()

	gate.admits++
	gate.costs = append(gate.costs, cost)

	if mode != "local_admin" {
		panic("unexpected mode " + mode)
	}

	if gate.refuse.Load() {
		return nil, &admission.Refusal{
			Reason:     admission.ReasonThrottled,
			RetryAfter: 6 * time.Second,
		}
	}

	return admission.NewAttempt(gate.succeeded, gate.failed), nil
}

// Client counts each peer as its own client.
func (*fakeGate) Client(req *http.Request) string { return req.RemoteAddr }

func (gate *fakeGate) succeeded() {
	gate.mu.Lock()
	defer gate.mu.Unlock()

	gate.successes++
}

func (gate *fakeGate) failed(reason admission.Reason) {
	gate.mu.Lock()
	defer gate.mu.Unlock()

	gate.failures = append(gate.failures, reason)
}

func (gate *fakeGate) snapshot() (admits, successes int, failures []admission.Reason) {
	gate.mu.Lock()
	defer gate.mu.Unlock()

	return gate.admits, gate.successes, append([]admission.Reason(nil), gate.failures...)
}

func serve(handler http.Handler, user, password string) *httptest.ResponseRecorder {
	return serveFrom(handler, "192.0.2.1:1234", user, password)
}

func serveFrom(handler http.Handler, peer, user, password string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet, "/", http.NoBody,
	)
	req.RemoteAddr = peer

	if user != "" || password != "" {
		req.SetBasicAuth(user, password)
	}

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	return rec
}

func TestMiddleware_CorrectPassword(t *testing.T) {
	t.Parallel()

	hashFile := writeHashFile(t)

	var capturedIdent identity.Identity

	inner := http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		capturedIdent, _ = identity.FromContext(req.Context())

		resp.WriteHeader(http.StatusOK)
	})

	gate := &fakeGate{}
	mw := localadmin.Middleware(localadmin.Config{PasswordFile: hashFile, Gate: gate})(inner)

	rec := serve(mw, "admin", "hunter2")

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200", rec.Code)
	}

	if capturedIdent.Role != identity.RoleAdmin {
		t.Errorf("role: got %q, want admin", capturedIdent.Role)
	}

	if capturedIdent.Source != "local_admin" {
		t.Errorf("source: got %q, want local_admin", capturedIdent.Source)
	}

	admits, successes, failures := gate.snapshot()
	if admits != 1 || successes != 1 || len(failures) != 0 {
		t.Errorf(
			"gate saw %d admits, %d successes, failures %v; want 1, 1, none",
			admits,
			successes,
			failures,
		)
	}

	if gate.costs[0] != admission.Expensive {
		t.Errorf("a bcrypt comparison was admitted as cost %d, want Expensive", gate.costs[0])
	}
}

// QA-20: a wrong password is challenged like a missing one, so a browser prompts again after a
// typo; and it spends its reservation, logged as bad_password.
func TestMiddleware_WrongPassword(t *testing.T) {
	t.Parallel()

	hashFile := writeHashFile(t)
	gate := &fakeGate{}
	mw := localadmin.Middleware(
		localadmin.Config{PasswordFile: hashFile, Gate: gate},
	)(
		http.NotFoundHandler(),
	)

	rec := serve(mw, "admin", "wrongpassword")

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status: got %d, want 401", rec.Code)
	}

	if got := rec.Header().Get("WWW-Authenticate"); got != realm {
		t.Errorf("WWW-Authenticate: got %q, want %q", got, realm)
	}

	_, successes, failures := gate.snapshot()
	if successes != 0 || len(failures) != 1 || failures[0] != admission.ReasonBadPassword {
		t.Errorf(
			"gate saw %d successes and failures %v; want 0 and [bad_password]",
			successes,
			failures,
		)
	}
}

func TestMiddleware_NoCredentials(t *testing.T) {
	t.Parallel()

	hashFile := writeHashFile(t)
	gate := &fakeGate{}
	mw := localadmin.Middleware(
		localadmin.Config{PasswordFile: hashFile, Gate: gate},
	)(
		http.NotFoundHandler(),
	)

	rec := serve(mw, "", "")

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status: got %d, want 401", rec.Code)
	}

	if got := rec.Header().Get("WWW-Authenticate"); got != realm {
		t.Errorf("WWW-Authenticate: got %q, want %q", got, realm)
	}

	if admits, _, _ := gate.snapshot(); admits != 0 {
		t.Errorf("a request with nothing to compare asked the gate %d times", admits)
	}
}

func TestMiddleware_MissingFile(t *testing.T) {
	t.Parallel()

	mw := localadmin.Middleware(
		localadmin.Config{PasswordFile: "/nonexistent/path.hash", Gate: &fakeGate{}},
	)(
		http.NotFoundHandler(),
	)

	rec := serve(mw, "admin", "anything")

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status: got %d, want 401", rec.Code)
	}

	if got := rec.Header().Get("WWW-Authenticate"); got != realm {
		t.Errorf("WWW-Authenticate: got %q, want %q", got, realm)
	}
}

func writeFile(t *testing.T, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "password.hash")

	err := os.WriteFile(path, []byte(content), 0o600)
	if err != nil {
		t.Fatalf("write file: %v", err)
	}

	return path
}

// LoadHash accepts only a bcrypt hash, and its error names the path but never the content — a
// plaintext password written where its hash belongs must not reach a log.
func TestLoadHash(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		path    func(t *testing.T) string
		wantErr error
	}{
		{"bcrypt_hash", writeHashFile, nil},
		{"bcrypt_hash_with_newline", func(t *testing.T) string {
			t.Helper()

			hash, err := bcrypt.GenerateFromPassword([]byte("hunter2"), bcrypt.MinCost)
			if err != nil {
				t.Fatalf("bcrypt: %v", err)
			}

			return writeFile(t, string(hash)+"\n")
		}, nil},
		{"missing", func(t *testing.T) string {
			t.Helper()

			return filepath.Join(t.TempDir(), "absent.hash")
		}, os.ErrNotExist},
		{"empty", func(t *testing.T) string {
			t.Helper()

			return writeFile(t, "")
		}, localadmin.ErrEmptyPasswordFile},
		{"whitespace", func(t *testing.T) string {
			t.Helper()

			return writeFile(t, " \n\t")
		}, localadmin.ErrEmptyPasswordFile},
		{"plaintext", func(t *testing.T) string {
			t.Helper()

			return writeFile(t, "hunter2")
		}, localadmin.ErrNotBcrypt},
		{"truncated_hash", func(t *testing.T) string {
			t.Helper()

			return writeFile(t, "$2a$10$abc")
		}, localadmin.ErrNotBcrypt},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			path := tc.path(t)

			hash, err := localadmin.LoadHash(path)
			if tc.wantErr == nil {
				if err != nil || len(hash) == 0 {
					t.Fatalf("LoadHash = (%q, %v), want a hash", hash, err)
				}

				return
			}

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("LoadHash error = %v, want %v", err, tc.wantErr)
			}

			if !strings.Contains(err.Error(), path) {
				t.Errorf("error %q does not name the path", err)
			}

			if strings.Contains(err.Error(), "hunter2") || strings.Contains(err.Error(), "'h'") {
				t.Errorf("error %q quotes the file's content", err)
			}
		})
	}
}

// An unusable file rejects every request, whatever it holds: the startup check refuses it first,
// and this is the second lock.
func TestMiddleware_UnusableFileRejectsEveryRequest(t *testing.T) {
	t.Parallel()

	for name, content := range map[string]string{"empty": "", "plaintext": "hunter2"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			mw := localadmin.Middleware(localadmin.Config{
				PasswordFile: writeFile(t, content),
				Gate:         &fakeGate{},
				Compare: func(hash, password []byte) error {
					if bytes.Equal(hash, password) {
						return nil
					}

					return bcrypt.ErrMismatchedHashAndPassword
				},
			})(http.NotFoundHandler())

			rec := serve(mw, "admin", content)
			if rec.Code != http.StatusUnauthorized {
				t.Errorf("status: got %d, want 401", rec.Code)
			}
		})
	}
}

// A refused admission is answered 429 with Retry-After, and the password is never compared.
func TestMiddleware_RefusedAdmissionComparesNothing(t *testing.T) {
	t.Parallel()

	var compares atomic.Int32

	gate := &fakeGate{}
	gate.refuse.Store(true)

	mw := localadmin.Middleware(localadmin.Config{
		PasswordFile: writeHashFile(t),
		Gate:         gate,
		Compare: func(hash, password []byte) error {
			compares.Add(1)

			return bcrypt.CompareHashAndPassword(hash, password)
		},
	})(http.NotFoundHandler())

	rec := serve(mw, "admin", "guess")

	if rec.Code != http.StatusTooManyRequests {
		t.Errorf("status: got %d, want 429", rec.Code)
	}

	if got := rec.Header().Get("Retry-After"); got != "6" {
		t.Errorf("Retry-After: got %q, want 6", got)
	}

	if compares.Load() != 0 {
		t.Errorf("a refused request was compared %d times", compares.Load())
	}
}

// The console polls: once bcrypt has accepted the password, a request carrying it skips bcrypt and
// the gate entirely, so it is served even while its client's failure budget is spent.
func TestMiddleware_VerifiedPasswordSkipsBcryptAndTheGate(t *testing.T) {
	t.Parallel()

	var compares atomic.Int32

	gate := &fakeGate{}
	mw := localadmin.Middleware(localadmin.Config{
		PasswordFile: writeHashFile(t),
		Gate:         gate,
		Compare: func(hash, password []byte) error {
			compares.Add(1)

			return bcrypt.CompareHashAndPassword(hash, password)
		},
	})(http.HandlerFunc(func(resp http.ResponseWriter, _ *http.Request) {
		resp.WriteHeader(http.StatusOK)
	}))

	if rec := serve(mw, "admin", "hunter2"); rec.Code != http.StatusOK {
		t.Fatalf("first request: got %d, want 200", rec.Code)
	}

	gate.refuse.Store(true)

	if rec := serve(mw, "admin", "guess"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("a wrong password with the budget spent: got %d, want 429", rec.Code)
	}

	for range 5 {
		if rec := serve(mw, "admin", "hunter2"); rec.Code != http.StatusOK {
			t.Fatalf("verified password while throttled: got %d, want 200", rec.Code)
		}
	}

	admits, _, _ := gate.snapshot()
	if compares.Load() != 1 || admits != 2 {
		t.Errorf(
			"bcrypt ran %d times and the gate was asked %d times; want 1 and 2",
			compares.Load(),
			admits,
		)
	}
}

// The verified password answers only for the clients that proved it: matching it is cheap, so a
// client whose budget is spent must not be able to keep guessing against it, its wrong guesses
// refused and the right one let in.
func TestMiddleware_VerifiedPasswordAnswersOnlyTheClientThatProvedIt(t *testing.T) {
	t.Parallel()

	gate := &fakeGate{}
	mw := localadmin.Middleware(localadmin.Config{
		PasswordFile: writeHashFile(t),
		Gate:         gate,
	})(http.HandlerFunc(func(resp http.ResponseWriter, _ *http.Request) {
		resp.WriteHeader(http.StatusOK)
	}))

	if rec := serveFrom(mw, "192.0.2.1:1234", "admin", "hunter2"); rec.Code != http.StatusOK {
		t.Fatalf("operator: got %d, want 200", rec.Code)
	}

	gate.refuse.Store(true)

	if rec := serveFrom(
		mw,
		"198.51.100.9:4000",
		"admin",
		"hunter2",
	); rec.Code != http.StatusTooManyRequests {
		t.Errorf("a throttled client sending the verified password: got %d, want 429", rec.Code)
	}

	if rec := serveFrom(mw, "192.0.2.1:1234", "admin", "hunter2"); rec.Code != http.StatusOK {
		t.Errorf("the operator's own client: got %d, want 200 from the cache", rec.Code)
	}
}

// The console's first page load sends many requests at once, none of them verified yet: they share
// one admission and one bcrypt instead of each spending its client's budget.
func TestMiddleware_ConcurrentFirstRequestsShareOneComparison(t *testing.T) {
	t.Parallel()

	const callers = 20

	var compares atomic.Int32

	gate := &fakeGate{}
	mw := localadmin.Middleware(localadmin.Config{
		PasswordFile: writeHashFile(t),
		Gate:         gate,
		Compare: func(hash, password []byte) error {
			compares.Add(1)
			time.Sleep(
				20 * time.Millisecond,
			) // a real elapsed window: bcrypt's cost, so the others arrive mid-comparison

			return bcrypt.CompareHashAndPassword(hash, password)
		},
	})(http.HandlerFunc(func(resp http.ResponseWriter, _ *http.Request) {
		resp.WriteHeader(http.StatusOK)
	}))

	var (
		wait  sync.WaitGroup
		start = make(chan struct{})
		codes = make(chan int, callers)
	)

	for range callers {
		wait.Go(func() {
			<-start

			codes <- serve(mw, "admin", "hunter2").Code
		})
	}

	close(start)
	wait.Wait()
	close(codes)

	for code := range codes {
		if code != http.StatusOK {
			t.Errorf("a concurrent first request got %d, want 200", code)
		}
	}

	if admits, _, _ := gate.snapshot(); compares.Load() != 1 || admits != 1 {
		t.Errorf(
			"bcrypt ran %d times and the gate was asked %d times; want 1 and 1",
			compares.Load(),
			admits,
		)
	}
}

// nil Gate fails closed: nothing is compared, and no password authenticates.
func TestMiddleware_NoGateComparesNothing(t *testing.T) {
	t.Parallel()

	var compares atomic.Int32

	mw := localadmin.Middleware(localadmin.Config{
		PasswordFile: writeHashFile(t),
		Compare: func([]byte, []byte) error {
			compares.Add(1)

			return nil
		},
	})(http.NotFoundHandler())

	if rec := serve(mw, "admin", "hunter2"); rec.Code != http.StatusTooManyRequests {
		t.Errorf("status: got %d, want 429", rec.Code)
	}

	if compares.Load() != 0 {
		t.Errorf("compared %d times without a gate", compares.Load())
	}
}

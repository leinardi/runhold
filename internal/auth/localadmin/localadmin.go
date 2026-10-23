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

// Package localadmin provides an auth middleware backed by a bcrypt-hashed
// password stored in a file, verified via HTTP Basic auth.
package localadmin

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/sync/singleflight"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/auth/admission"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/logger"
)

const (
	wwwAuthenticate = "WWW-Authenticate"
	realmHeader     = `Basic realm="runhold"`

	// mode is how this check names itself to the admission gate and in its failure logs.
	mode = "local_admin"

	// cacheKeyBytes is the size of the per-process HMAC key: SHA-256's output size.
	cacheKeyBytes = 32

	// cacheMaxClients bounds the clients the verified password is remembered for: an operator's
	// few browsers and devices, with the least recently verified one forgotten first.
	cacheMaxClients = 16
)

var (
	// ErrEmptyPasswordFile is a password file with nothing in it but whitespace.
	ErrEmptyPasswordFile = errors.New("password file is empty")
	// ErrNotBcrypt is a password file whose content is not a bcrypt hash — most often the plaintext
	// password itself, written where its hash belongs.
	ErrNotBcrypt = errors.New("password file does not hold a bcrypt hash")
)

// Config configures the local-admin auth middleware.
type Config struct {
	// PasswordFile is the path to a file containing a bcrypt-hashed password.
	PasswordFile string
	// Gate admits each bcrypt comparison. nil is admission.ClosedGate: nothing is compared, so only a
	// password already verified could authenticate, and none ever is.
	Gate admission.Gate
	// Compare replaces bcrypt.CompareHashAndPassword, for tests. nil means bcrypt.
	Compare func(hash, password []byte) error
}

// Middleware returns an http.Handler middleware that authenticates requests via
// HTTP Basic auth against a bcrypt-hashed password read from a file.
// Successful authentication grants RoleAdmin to the caller.
//
// Only a password not verified before costs a bcrypt, and only that one asks the gate: the
// console polls, and a throttle on every request would throttle the operator.
func Middleware(cfg Config) func(http.Handler) http.Handler {
	// The controller refuses to start on an unusable file (LoadHash in main), so this is the second
	// lock: a construction path that skipped that check still rejects every request.
	hash, loadErr := LoadHash(cfg.PasswordFile)
	if loadErr != nil {
		logger.L().Warn("local_admin password file unusable; all requests will be rejected",
			slog.String("err", loadErr.Error()),
		)
	}

	gate := cfg.Gate
	if gate == nil {
		gate = admission.ClosedGate{}
	}

	compare := cfg.Compare
	if compare == nil {
		compare = bcrypt.CompareHashAndPassword
	}

	check := &checker{
		hash:     hash,
		gate:     gate,
		compare:  compare,
		verified: newVerifiedCache(),
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
			if loadErr != nil {
				challenge(resp)

				return
			}

			_, password, ok := req.BasicAuth()
			if !ok {
				challenge(resp)

				return
			}

			outcome := check.verify(req, password)
			if outcome.refusal != nil {
				admission.WriteRefusal(resp, outcome.refusal)

				return
			}

			if !outcome.ok {
				challenge(resp)

				return
			}

			ident := identity.Identity{
				Actor:  "admin",
				Role:   identity.RoleAdmin,
				Source: "local_admin",
			}
			next.ServeHTTP(resp, req.WithContext(identity.NewContext(req.Context(), ident)))
		})
	}
}

// checker decides whether a Basic password is the admin's.
type checker struct {
	hash     []byte
	gate     admission.Gate
	compare  func(hash, password []byte) error
	verified *verifiedCache
	flights  singleflight.Group
}

// outcome is a check's answer: authenticated, refused before any comparison, or neither.
type outcome struct {
	ok      bool
	refusal *admission.Refusal
}

// verify answers from the verified cache when it can. Otherwise concurrent requests from one
// client carrying the same password share one admission and one bcrypt: the console's first page
// load sends a dozen requests at once, before any of them has been verified, and each asking on its
// own would trip the throttle meant for guessers.
func (check *checker) verify(req *http.Request, password string) outcome {
	client := check.gate.Client(req)
	if check.verified.holds(password, client) {
		return outcome{ok: true}
	}

	flight, shared := check.verified.flightKey(password, client)
	if !shared {
		return check.compareAdmitted(req, password, client)
	}

	result, _, _ := check.flights.Do(flight, func() (any, error) {
		if check.verified.holds(password, client) {
			return outcome{ok: true}, nil
		}

		return check.compareAdmitted(req, password, client), nil
	})

	answer, _ := result.(outcome)

	return answer
}

// compareAdmitted runs bcrypt once the gate has admitted it, and remembers a password it accepts.
func (check *checker) compareAdmitted(req *http.Request, password, client string) outcome {
	attempt, refusal := check.gate.Admit(req, mode, admission.Expensive)
	if refusal != nil {
		return outcome{refusal: refusal}
	}

	// An attempt ends once, so this is a no-op on every normal path. It is there for a comparison
	// that panics: an attempt left open would hold its slot in the global bound for good.
	defer attempt.Failed(admission.ReasonBadPassword)

	if check.compare(check.hash, []byte(password)) != nil {
		attempt.Failed(admission.ReasonBadPassword)

		return outcome{}
	}

	attempt.Succeeded()
	check.verified.remember(password, client)

	return outcome{ok: true}
}

// challenge answers 401 with the Basic challenge, on every refusal alike: a browser prompts again
// after a typo only when the challenge is there, and its absence would tell a guesser which branch
// refused.
func challenge(resp http.ResponseWriter) {
	resp.Header().Set(wwwAuthenticate, realmHeader)
	apierr.WriteUnauthenticated(resp)
}

// LoadHash reads the bcrypt hash local_admin verifies passwords against. A file that cannot be
// read, holds nothing, or holds something other than a bcrypt hash is an error naming the path and
// never the content: bcrypt's own parse error quotes the file's first byte, which for a plaintext
// password written in place of its hash is a byte of the password.
func LoadHash(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read password file %q: %w", path, err)
	}

	hash := []byte(strings.TrimSpace(string(data)))
	if len(hash) == 0 {
		return nil, fmt.Errorf("%w: %q", ErrEmptyPasswordFile, path)
	}

	_, costErr := bcrypt.Cost(hash)
	if costErr != nil {
		return nil, fmt.Errorf("%w: %q", ErrNotBcrypt, path)
	}

	return hash, nil
}

// verifiedCache remembers the one password bcrypt last accepted, as an HMAC under a key drawn at
// startup, so a request carrying it skips bcrypt. It holds a MAC, never the password: the key never
// leaves the process, and neither is logged. One entry, because there is one password, kept for the
// life of the process, which is how long the hash file stays loaded.
//
// The entry answers only for the clients that proved the password through bcrypt. Matching a MAC is
// cheap, so an entry that answered anyone would let a client whose failure budget is spent keep
// guessing at full speed, its wrong guesses refused and the right one let in; bound to the
// verifying clients, a guess from anywhere else still goes through the limiter.
type verifiedCache struct {
	key []byte

	mu      sync.Mutex
	mac     []byte
	clients []string // least recently verified first
}

// newVerifiedCache returns a cache with a fresh key, or a disabled one when no key could be drawn:
// every request then pays a bcrypt, which is slower and nothing worse.
func newVerifiedCache() *verifiedCache {
	key := make([]byte, cacheKeyBytes)

	_, err := rand.Read(key)
	if err != nil {
		logger.L().Warn("local_admin verified-password cache disabled",
			slog.String("err", err.Error()),
		)

		return &verifiedCache{}
	}

	return &verifiedCache{key: key}
}

func (cache *verifiedCache) holds(password, client string) bool {
	if cache.key == nil {
		return false
	}

	mac := cache.sum(password)

	cache.mu.Lock()
	defer cache.mu.Unlock()

	return cache.mac != nil && hmac.Equal(cache.mac, mac) && slices.Contains(cache.clients, client)
}

func (cache *verifiedCache) remember(password, client string) {
	if cache.key == nil {
		return
	}

	mac := cache.sum(password)

	cache.mu.Lock()
	defer cache.mu.Unlock()

	if !hmac.Equal(cache.mac, mac) {
		cache.mac, cache.clients = mac, nil
	}

	cache.clients = slices.DeleteFunc(
		cache.clients,
		func(known string) bool { return known == client },
	)
	if len(cache.clients) == cacheMaxClients {
		cache.clients = cache.clients[1:]
	}

	cache.clients = append(cache.clients, client)
}

// flightKey names the verification of password for client, so concurrent identical requests can
// share one; false when the cache is disabled and has no key to name it with.
func (cache *verifiedCache) flightKey(password, client string) (string, bool) {
	if cache.key == nil {
		return "", false
	}

	return string(cache.sum(password)) + "\x00" + client, true
}

func (cache *verifiedCache) sum(password string) []byte {
	mac := hmac.New(sha256.New, cache.key)
	_, _ = mac.Write([]byte(password))

	return mac.Sum(nil)
}

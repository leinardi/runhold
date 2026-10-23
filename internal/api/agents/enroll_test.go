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

package agents_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/api/agents"
	"github.com/leinardi/runhold/internal/auth/agenttoken"
	"github.com/leinardi/runhold/internal/db/dbtest"
)

const testBootstrap = "bootstrap-secret"

// allowAll is an EnrollLimiter that never throttles.
type allowAll struct{}

func (allowAll) AllowEnroll(*http.Request) bool { return true }

func (allowAll) RetryAfter() time.Duration { return time.Minute }

// denyAll is an EnrollLimiter that always throttles.
type denyAll struct{}

func (denyAll) AllowEnroll(*http.Request) bool { return false }

// denyAllRetryAfter is what denyAll tells a throttled client to wait.
const denyAllRetryAfter = 30 * time.Second

func (denyAll) RetryAfter() time.Duration { return denyAllRetryAfter }

const validEnrollBody = `{"hostname":"castor","os":"linux","arch":"amd64","engineVersion":"27.4.0","swarmRole":"worker"}`

type enrollResult struct {
	status     int
	code       string
	agentID    string
	agentToken string
	retryAfter string
}

func postEnroll(t *testing.T, hdl *agents.Handler, bearer, body string) enrollResult {
	t.Helper()

	authorization := ""
	if bearer != "" {
		authorization = "Bearer " + bearer
	}

	return postEnrollAuthorization(t, hdl, authorization, body)
}

func postEnrollAuthorization(
	t *testing.T,
	hdl *agents.Handler,
	authorization, body string,
) enrollResult {
	t.Helper()

	req := httptest.NewRequestWithContext(
		context.Background(), http.MethodPost, "/api/agents/enroll", strings.NewReader(body),
	)
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}

	rec := httptest.NewRecorder()
	hdl.Enroll(rec, req)

	var decoded struct {
		Code       string `json:"code"`
		AgentID    string `json:"agentId"`
		AgentToken string `json:"agentToken"`
	}

	_ = json.Unmarshal(rec.Body.Bytes(), &decoded)

	return enrollResult{
		rec.Code,
		decoded.Code,
		decoded.AgentID,
		decoded.AgentToken,
		rec.Header().Get("Retry-After"),
	}
}

func TestEnroll_IssuesAToken(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	hdl := newTestHandler(queries, testBootstrap, allowAll{})

	got := postEnroll(t, hdl, testBootstrap, validEnrollBody)
	if got.status != http.StatusCreated || got.agentID == "" || got.agentToken == "" {
		t.Fatalf("enroll = %+v, want 201 with an agentId and agentToken", got)
	}

	agent, err := queries.GetAgentByID(context.Background(), got.agentID)
	if err != nil {
		t.Fatalf("get agent: %v", err)
	}

	if !agenttoken.Verify(got.agentToken, agent.TokenHash) || agent.SwarmRole != "worker" {
		t.Errorf("stored agent = %+v, want the issued token's hash and swarm role worker", agent)
	}
}

func TestEnroll_BootstrapTokenIsTheBearerToken(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		configured, bearer, body string
		want                     int
	}{
		"no_bearer":           {testBootstrap, "", validEnrollBody, http.StatusUnauthorized},
		"wrong_bearer":        {testBootstrap, "guess", validEnrollBody, http.StatusUnauthorized},
		"enrollment_closed":   {"", "", validEnrollBody, http.StatusUnauthorized},
		"closed_empty_bearer": {"", " ", validEnrollBody, http.StatusUnauthorized},
		"token_in_body_only": {
			testBootstrap,
			"",
			`{"bootstrapToken":"bootstrap-secret","hostname":"castor"}`,
			http.StatusUnauthorized,
		},
		"token_in_body_extra": {
			testBootstrap,
			testBootstrap,
			`{"bootstrapToken":"x","hostname":"castor","os":"","arch":"","engineVersion":""}`,
			http.StatusBadRequest,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			hdl := newTestHandler(dbtest.Queries(t), tc.configured, allowAll{})
			if got := postEnroll(t, hdl, tc.bearer, tc.body); got.status != tc.want {
				t.Errorf("status %d, want %d", got.status, tc.want)
			}
		})
	}
}

// The bootstrap token is read in the Bearer scheme, whose name is case-insensitive.
func TestEnroll_BearerSchemeIsCaseInsensitive(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		authorization string
		want          int
	}{
		"canonical":    {"Bearer " + testBootstrap, http.StatusCreated},
		"lower_case":   {"bearer " + testBootstrap, http.StatusCreated},
		"upper_case":   {"BEARER " + testBootstrap, http.StatusCreated},
		"padded":       {"Bearer   " + testBootstrap + "  ", http.StatusCreated},
		"other_scheme": {"Basic " + testBootstrap, http.StatusUnauthorized},
		"no_separator": {"Bearer" + testBootstrap, http.StatusUnauthorized},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			hdl := newTestHandler(dbtest.Queries(t), testBootstrap, allowAll{})
			if got := postEnrollAuthorization(
				t,
				hdl,
				tc.authorization,
				validEnrollBody,
			); got.status != tc.want {
				t.Errorf("status %d, want %d", got.status, tc.want)
			}
		})
	}
}

func TestEnroll_RejectsMalformedBodies(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		body string
		want int
		code string
	}{
		"too_large": {
			`{"hostname":"castor","os":"` + strings.Repeat("x", 8<<10) + `"}`,
			http.StatusRequestEntityTooLarge, "body_too_large",
		},
		"not_json": {`hostname=castor`, http.StatusBadRequest, "invalid_body"},
		"unknown_field": {
			`{"hostname":"castor","os":"","arch":"","engineVersion":"","extra":1}`,
			http.StatusBadRequest,
			"invalid_body",
		},
		"trailing_data": {validEnrollBody + `{}`, http.StatusBadRequest, "invalid_body"},
		"empty_hostname": {
			`{"hostname":"","os":"linux","arch":"amd64","engineVersion":"1"}`,
			http.StatusBadRequest,
			"invalid_field",
		},
		"revoked_suffix": {
			`{"hostname":"castor~revoked-x","os":"linux","arch":"amd64","engineVersion":"1"}`,
			http.StatusBadRequest,
			"invalid_field",
		},
		"hostname_space": {
			`{"hostname":"cas tor","os":"linux","arch":"amd64","engineVersion":"1"}`,
			http.StatusBadRequest,
			"invalid_field",
		},
		"hostname_too_long": {
			`{"hostname":"` + strings.Repeat(
				"a",
				254,
			) + `","os":"linux","arch":"amd64","engineVersion":"1"}`,
			http.StatusBadRequest,
			"invalid_field",
		},
		"control_in_os": {
			`{"hostname":"castor","os":"lin\nux","arch":"amd64","engineVersion":"1"}`,
			http.StatusBadRequest,
			"invalid_field",
		},
		"os_too_long": {
			`{"hostname":"castor","os":"` + strings.Repeat(
				"x",
				129,
			) + `","arch":"amd64","engineVersion":"1"}`,
			http.StatusBadRequest,
			"invalid_field",
		},
		"bad_swarm_role": {
			`{"hostname":"castor","os":"linux","arch":"amd64","engineVersion":"1","swarmRole":"boss"}`,
			http.StatusBadRequest,
			"invalid_field",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			queries := dbtest.Queries(t)
			hdl := newTestHandler(queries, testBootstrap, allowAll{})

			got := postEnroll(t, hdl, testBootstrap, tc.body)
			if got.status != tc.want || got.code != tc.code {
				t.Errorf("enroll = (%d, %q), want (%d, %q)", got.status, got.code, tc.want, tc.code)
			}

			listed, err := queries.ListAgents(context.Background())
			if err != nil || len(listed) != 0 {
				t.Errorf(
					"agents after a rejected enrollment = %d (err %v), want none",
					len(listed),
					err,
				)
			}
		})
	}
}

func TestEnroll_MissingSwarmRoleMeansNone(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	hdl := newTestHandler(queries, testBootstrap, allowAll{})

	got := postEnroll(
		t,
		hdl,
		testBootstrap,
		`{"hostname":"castor","os":"linux","arch":"amd64","engineVersion":"1"}`,
	)
	if got.status != http.StatusCreated {
		t.Fatalf("status %d, want 201", got.status)
	}

	agent, err := queries.GetAgentByID(context.Background(), got.agentID)
	if err != nil || agent.SwarmRole != "none" {
		t.Errorf("swarm role = %q (err %v), want none", agent.SwarmRole, err)
	}
}

func TestEnroll_RateLimitedBeforeAuthentication(t *testing.T) {
	t.Parallel()

	hdl := newTestHandler(dbtest.Queries(t), testBootstrap, denyAll{})

	got := postEnroll(t, hdl, testBootstrap, validEnrollBody)
	if got.status != http.StatusTooManyRequests || got.code != "rate_limited" {
		t.Errorf("enroll = (%d, %q), want (429, rate_limited)", got.status, got.code)
	}

	// The throttled agent is told how long the limiter needs, in the seconds every 429 uses.
	if got.retryAfter != "30" {
		t.Errorf("Retry-After = %q, want 30", got.retryAfter)
	}
}

// TestEnroll_DuplicateHostnameConflictsUntilRevoked covers the whole lifecycle of one hostname: a
// live agent blocks a second enrollment, and once revoked the next enrollment reclaims the same
// agent_id with a new token.
func TestEnroll_DuplicateHostnameConflictsUntilRevoked(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	hdl := newTestHandler(queries, testBootstrap, allowAll{})

	first := postEnroll(t, hdl, testBootstrap, validEnrollBody)
	if first.status != http.StatusCreated {
		t.Fatalf("first enroll status %d, want 201", first.status)
	}

	second := postEnroll(t, hdl, testBootstrap, validEnrollBody)
	if second.status != http.StatusConflict || second.code != "hostname_enrolled" {
		t.Fatalf(
			"second enroll = (%d, %q), want (409, hostname_enrolled)",
			second.status,
			second.code,
		)
	}

	agent, err := queries.GetAgentByID(context.Background(), first.agentID)
	if err != nil || !agenttoken.Verify(first.agentToken, agent.TokenHash) {
		t.Fatalf(
			"the first agent's token no longer verifies after a refused enrollment (err %v)",
			err,
		)
	}

	_, err = queries.RevokeAgent(context.Background(), first.agentID, time.Now())
	if err != nil {
		t.Fatalf("revoke: %v", err)
	}

	third := postEnroll(t, hdl, testBootstrap, validEnrollBody)
	if third.status != http.StatusCreated || third.agentID != first.agentID {
		t.Fatalf("enroll after revoke = %+v, want 201 reusing agent %s", third, first.agentID)
	}

	if third.agentToken == first.agentToken {
		t.Error("re-enrollment returned the old token")
	}
}

// TestEnroll_ConcurrentSameHostnameExactlyOneWins: every enrollment of one hostname races; the
// database decides, so exactly one gets 201, every other gets 409, and one row exists.
func TestEnroll_ConcurrentSameHostnameExactlyOneWins(t *testing.T) {
	t.Parallel()

	const attempts = 16

	for _, revokedFirst := range []bool{false, true} {
		queries := dbtest.Queries(t)
		hdl := newTestHandler(queries, testBootstrap, allowAll{})

		if revokedFirst {
			seeded := postEnroll(t, hdl, testBootstrap, validEnrollBody)

			_, err := queries.RevokeAgent(context.Background(), seeded.agentID, time.Now())
			if err != nil {
				t.Fatalf("revoke: %v", err)
			}
		}

		var (
			mu       sync.Mutex
			statuses = map[int]int{}
			start    sync.WaitGroup
			done     sync.WaitGroup
		)

		start.Add(1)

		for range attempts {
			done.Go(func() {
				start.Wait()

				got := postEnroll(t, hdl, testBootstrap, validEnrollBody)

				mu.Lock()
				statuses[got.status]++
				mu.Unlock()
			})
		}

		start.Done()
		done.Wait()

		if statuses[http.StatusCreated] != 1 || statuses[http.StatusConflict] != attempts-1 {
			t.Errorf(
				"revoked first %v: statuses = %v, want one 201 and %d 409",
				revokedFirst,
				statuses,
				attempts-1,
			)
		}

		listed, err := queries.ListAgents(context.Background())
		if err != nil || len(listed) != 1 {
			t.Errorf(
				"revoked first %v: %d agent rows (err %v), want 1",
				revokedFirst,
				len(listed),
				err,
			)
		}
	}
}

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

// Package agents implements HTTP handlers for agent enrollment and listing.
package agents

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/auth/agenttoken"
	"github.com/leinardi/runhold/internal/auth/bearer"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/retryafter"
)

// EnrollLimiter decides whether an enrollment attempt may proceed. Enrollment is public in every
// auth mode, so it is throttled per client before the bootstrap token is even checked.
type EnrollLimiter interface {
	AllowEnroll(req *http.Request) bool
	// RetryAfter is how long a throttled client should wait before its next attempt can pass.
	RetryAfter() time.Duration
}

// Handler provides HTTP handlers for the /api/agents routes.
type Handler struct {
	queries        *db.Queries
	bootstrapToken string
	limiter        EnrollLimiter
	fence          SessionFence
	publisher      AuditPublisher
}

// New returns a Handler. limiter throttles enrollment attempts; fence and publisher are what
// revocation needs — the hub's per-agent fence and the announcer for an audit row this package
// writes itself (see Revoke). publisher may be nil, in which case revocations are still recorded
// and simply announced to nobody; fence may not.
func New(
	queries *db.Queries,
	bootstrapToken string,
	limiter EnrollLimiter,
	fence SessionFence,
	publisher AuditPublisher,
) *Handler {
	return &Handler{
		queries:        queries,
		bootstrapToken: bootstrapToken,
		limiter:        limiter,
		fence:          fence,
		publisher:      publisher,
	}
}

// maxEnrollBodyBytes bounds the enrollment body; a real one is a few hundred bytes.
const maxEnrollBodyBytes = 4 << 10

// Field bounds. A hostname is at most 253 characters (RFC 1035); the rest are short version and
// platform strings.
const (
	maxHostnameLen = 253
	maxFieldLen    = 128
)

// hostnamePattern is what an enrolling hostname may look like: DNS-ish characters, starting with a
// letter or digit. "~" is excluded on purpose — migration 041 renames revoked duplicates with a
// "~revoked-" suffix, and no live enrollment may claim a name of that shape.
var hostnamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// swarmRoles are the accepted swarmRole values; empty means none.
var swarmRoles = map[string]bool{"manager": true, "worker": true, "none": true}

// enrollRequest is the body expected by POST /api/agents/enroll. The bootstrap token is not part of
// it: it travels as the bearer token.
type enrollRequest struct {
	Hostname      string `json:"hostname"`
	OS            string `json:"os"`
	Arch          string `json:"arch"`
	EngineVersion string `json:"engineVersion"`
	SwarmRole     string `json:"swarmRole,omitempty"`
}

// enrollResponse is returned by a successful enrollment.
type enrollResponse struct {
	AgentID    string `json:"agentId"`
	AgentToken string `json:"agentToken"`
}

// agentJSON is the JSON representation returned by GET /api/agents.
type agentJSON struct {
	AgentID  string `json:"agentId"`
	Hostname string `json:"hostname"`
	// DisplayName is what an operator calls this host; Hostname is what the machine calls itself.
	// Both are sent, because a console that showed only the chosen name would hide the identity a
	// `docker node ls` prints.
	DisplayName   string `json:"displayName"`
	OS            string `json:"os"`
	Arch          string `json:"arch"`
	EngineVersion string `json:"engineVersion"`
	SwarmRole     string `json:"swarmRole"`
	Status        string `json:"status"`
	// RevokedAt is when an admin withdrew this agent's credential, null while it is enrolled.
	// Status keeps its connection meaning — a revoked agent reads as offline, because its session
	// was torn down — and revocation is reported as the separate fact it is.
	RevokedAt  *string `json:"revokedAt"`
	EnrolledAt string  `json:"enrolledAt"`
	LastSeenAt *string `json:"lastSeenAt"`
	LastError  *string `json:"lastError"`
	NodeID     *string `json:"nodeId"`
	// Version is the Runhold build the agent reported, null when it did not say which.
	Version *string `json:"version"`
}

// displayName is what to call this agent. Empty means nobody has named it — a row written before
// migration 037's backfill, or one whose hello has not arrived yet — and the host's own name is the
// honest answer there rather than a blank.
func displayName(row *db.Agent) string {
	if row.DisplayName != "" {
		return row.DisplayName
	}

	return row.Hostname
}

// Enroll handles POST /api/agents/enroll.
//
// Order matters: the rate limit runs first so brute-forcing the bootstrap token is throttled, then
// the token, then the body. A hostname is enrolled at most once — a new one is inserted, a revoked
// one is reclaimed with its agent_id intact, and any other existing one is a conflict until an
// admin revokes it. Both writes are single statements the database arbitrates, so of any number of
// concurrent enrollments of one hostname exactly one succeeds and the rest see 409.
func (hdl *Handler) Enroll(resp http.ResponseWriter, req *http.Request) {
	if !hdl.limiter.AllowEnroll(req) {
		// The delay lets a well-behaved agent wait for the token instead of guessing a backoff that
		// may come back before it.
		retryafter.Set(resp.Header(), hdl.limiter.RetryAfter())
		apierr.WriteError(resp, http.StatusTooManyRequests, "rate_limited",
			"too many enrollment attempts; retry later")

		return
	}

	if !hdl.bootstrapTokenValid(req) {
		apierr.WriteUnauthenticated(resp)

		return
	}

	body, ok := decodeEnrollRequest(resp, req)
	if !ok {
		return
	}

	rawToken, hash, err := agenttoken.Generate()
	if err != nil {
		apierr.WriteInternal(resp, "generate agent token", err)

		return
	}

	agentID, err := hdl.enrollHostname(req.Context(), &body, hash)

	switch {
	case errors.Is(err, errHostnameEnrolled):
		apierr.WriteError(
			resp,
			http.StatusConflict,
			"hostname_enrolled",
			"this hostname already has an enrolled agent; an admin must revoke it before it can enroll again",
		)
	case err != nil:
		apierr.WriteInternal(resp, "enroll agent", err)
	default:
		logger.L().Info("agent enrolled",
			slog.String("agent_id", agentID),
			slog.String("hostname", body.Hostname),
		)

		apierr.WriteJSONStatus(resp, http.StatusCreated, "encode enroll response",
			enrollResponse{AgentID: agentID, AgentToken: rawToken})
	}
}

// List handles GET /api/agents.
func (hdl *Handler) List(resp http.ResponseWriter, req *http.Request) {
	agentRows, err := hdl.queries.ListAgents(req.Context())
	if err != nil {
		apierr.WriteInternal(resp, "list agents", err)

		return
	}

	result := make([]agentJSON, 0, len(agentRows))

	for idx := range agentRows {
		row := &agentRows[idx]
		rec := agentJSON{
			AgentID:       row.AgentID,
			Hostname:      row.Hostname,
			DisplayName:   displayName(row),
			OS:            row.OS,
			Arch:          row.Arch,
			EngineVersion: row.EngineVersion,
			SwarmRole:     row.SwarmRole,
			Status:        row.Status,
			EnrolledAt:    row.EnrolledAt.Format(time.RFC3339),
		}

		if row.RevokedAt.Valid {
			revokedAt := row.RevokedAt.Time.Format(time.RFC3339)
			rec.RevokedAt = &revokedAt
		}

		if row.LastSeenAt.Valid {
			lastSeen := row.LastSeenAt.Time.Format(time.RFC3339)
			rec.LastSeenAt = &lastSeen
		}

		if row.LastError.Valid {
			rec.LastError = &row.LastError.String
		}

		if row.NodeID.Valid {
			rec.NodeID = &row.NodeID.String
		}

		if row.AgentVersion != "" {
			rec.Version = &row.AgentVersion
		}

		result = append(result, rec)
	}

	apierr.WriteJSONStatus(resp, http.StatusOK, "encode agents list", result)
}

// errHostnameEnrolled is enrollHostname's answer when the hostname belongs to a live agent.
var errHostnameEnrolled = errors.New("hostname already enrolled")

// enrollHostname inserts a new agent for body.Hostname or, when the hostname exists, reclaims it if
// and only if its agent is revoked. It returns the agent ID the token was issued for.
func (hdl *Handler) enrollHostname(
	ctx context.Context,
	body *enrollRequest,
	hash string,
) (string, error) {
	now := time.Now().UTC()
	agentID := uuid.New().String()

	err := hdl.queries.InsertAgent(ctx, &db.InsertAgentParams{
		AgentID:   agentID,
		TokenHash: hash,
		Hostname:  body.Hostname,
		// Named by its host until an operator says otherwise: an unnamed agent would show as a
		// blank in every list that prefers the display name.
		DisplayName:   body.Hostname,
		OS:            body.OS,
		Arch:          body.Arch,
		EngineVersion: body.EngineVersion,
		SwarmRole:     body.SwarmRole,
		EnrolledAt:    now,
	})
	if err == nil {
		return agentID, nil
	}

	if !errors.Is(err, db.ErrAgentHostnameTaken) {
		return "", fmt.Errorf("insert agent: %w", err)
	}

	agentID, err = hdl.queries.ReenrollRevokedAgent(ctx, &db.ReenrollAgentParams{
		Hostname:      body.Hostname,
		TokenHash:     hash,
		OS:            body.OS,
		Arch:          body.Arch,
		EngineVersion: body.EngineVersion,
		SwarmRole:     body.SwarmRole,
		EnrolledAt:    now,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return "", errHostnameEnrolled
	}

	if err != nil {
		return "", fmt.Errorf("reenroll revoked agent: %w", err)
	}

	return agentID, nil
}

// bootstrapTokenValid reports whether req carries the configured bootstrap token as its bearer
// token. With no bootstrap token configured, enrollment is closed.
func (hdl *Handler) bootstrapTokenValid(req *http.Request) bool {
	presented, ok := bearer.Token(req.Header.Get("Authorization"))

	return ok && hdl.bootstrapToken != "" &&
		subtle.ConstantTimeCompare([]byte(presented), []byte(hdl.bootstrapToken)) == 1
}

// decodeEnrollRequest reads and validates the enrollment body: bounded in size, strict about
// unknown fields and trailing data, and every field checked. On failure it writes the response
// itself and returns ok=false.
func decodeEnrollRequest(resp http.ResponseWriter, req *http.Request) (enrollRequest, bool) {
	var body enrollRequest

	dec := json.NewDecoder(http.MaxBytesReader(resp, req.Body, maxEnrollBodyBytes))
	dec.DisallowUnknownFields()

	err := dec.Decode(&body)
	if err == nil && dec.More() {
		err = errTrailingData
	}

	var tooLarge *http.MaxBytesError

	switch {
	case errors.As(err, &tooLarge):
		apierr.WriteError(resp, http.StatusRequestEntityTooLarge, "body_too_large",
			"request body too large")

		return enrollRequest{}, false
	case err != nil:
		apierr.WriteError(resp, http.StatusBadRequest, "invalid_body", "invalid request body")

		return enrollRequest{}, false
	}

	if body.SwarmRole == "" {
		body.SwarmRole = "none"
	}

	problem := validateEnrollRequest(&body)
	if problem != "" {
		apierr.WriteError(resp, http.StatusBadRequest, "invalid_field", problem)

		return enrollRequest{}, false
	}

	return body, true
}

// errTrailingData marks a body with anything after its JSON object.
var errTrailingData = errors.New("trailing data after the request object")

// validateEnrollRequest returns a description of the first invalid field, or "" when all are valid.
func validateEnrollRequest(body *enrollRequest) string {
	if len(body.Hostname) > maxHostnameLen || !hostnamePattern.MatchString(body.Hostname) {
		return "hostname must be 1-253 characters of letters, digits, '.', '_' or '-', starting with a letter or digit"
	}

	for name, value := range map[string]string{
		"os": body.OS, "arch": body.Arch, "engineVersion": body.EngineVersion,
	} {
		if len(value) > maxFieldLen || strings.ContainsFunc(value, isControlOrSpaceOtherThanBlank) {
			return name + " must be at most 128 printable characters"
		}
	}

	if !swarmRoles[body.SwarmRole] {
		return "swarmRole must be manager, worker or none"
	}

	return ""
}

// isControlOrSpaceOtherThanBlank rejects control characters and any whitespace but a plain space.
func isControlOrSpaceOtherThanBlank(r rune) bool {
	return unicode.IsControl(r) || (unicode.IsSpace(r) && r != ' ')
}

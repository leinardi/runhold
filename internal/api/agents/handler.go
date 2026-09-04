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
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/leinardi/runhold/internal/auth/agenttoken"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/logger"
)

const contentTypeJSON = "application/json"

// Handler provides HTTP handlers for the /api/agents routes.
type Handler struct {
	queries        *db.Queries
	bootstrapToken string
}

// New returns a Handler.
func New(queries *db.Queries, bootstrapToken string) *Handler {
	return &Handler{queries: queries, bootstrapToken: bootstrapToken}
}

// enrollRequest is the body expected by POST /api/agents/enroll.
type enrollRequest struct {
	BootstrapToken string `json:"bootstrapToken"`
	Hostname       string `json:"hostname"`
	OS             string `json:"os"`
	Arch           string `json:"arch"`
	EngineVersion  string `json:"engineVersion"`
	SwarmRole      string `json:"swarmRole"`
}

// enrollResponse is returned by a successful enrollment.
type enrollResponse struct {
	AgentID string `json:"agentId"`
	Token   string `json:"token"`
}

// agentJSON is the JSON representation returned by GET /api/agents.
type agentJSON struct {
	AgentID  string `json:"agentId"`
	Hostname string `json:"hostname"`
	// DisplayName is what an operator calls this host; Hostname is what the machine calls itself.
	// Both are sent, because a console that showed only the chosen name would hide the identity a
	// `docker node ls` prints.
	DisplayName   string  `json:"displayName"`
	OS            string  `json:"os"`
	Arch          string  `json:"arch"`
	EngineVersion string  `json:"engineVersion"`
	SwarmRole     string  `json:"swarmRole"`
	Status        string  `json:"status"`
	EnrolledAt    string  `json:"enrolledAt"`
	LastSeenAt    *string `json:"lastSeenAt"`
	LastError     *string `json:"lastError"`
	NodeID        *string `json:"nodeId"`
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
func (hdl *Handler) Enroll(resp http.ResponseWriter, req *http.Request) {
	var body enrollRequest

	err := json.NewDecoder(req.Body).Decode(&body)
	if err != nil {
		http.Error(resp, "invalid request body", http.StatusBadRequest)

		return
	}

	if hdl.bootstrapToken == "" ||
		subtle.ConstantTimeCompare([]byte(body.BootstrapToken), []byte(hdl.bootstrapToken)) != 1 {
		http.Error(resp, "unauthorized", http.StatusUnauthorized)

		return
	}

	rawToken, hash, tokenErr := agenttoken.Generate()
	if tokenErr != nil {
		logger.L().Error("generate agent token", slog.String("err", tokenErr.Error()))
		http.Error(resp, "internal error", http.StatusInternalServerError)

		return
	}

	now := time.Now().UTC()

	existing, hostnameErr := hdl.queries.GetAgentByHostname(req.Context(), body.Hostname)
	if hostnameErr != nil && !errors.Is(hostnameErr, sql.ErrNoRows) {
		logger.L().Error("check hostname", slog.String("err", hostnameErr.Error()))
		http.Error(resp, "internal error", http.StatusInternalServerError)

		return
	}

	var agentID string

	if existing != nil {
		agentID, hostnameErr = hdl.queries.ReenrollAgent(req.Context(), &db.ReenrollAgentParams{
			Hostname:      body.Hostname,
			TokenHash:     hash,
			OS:            body.OS,
			Arch:          body.Arch,
			EngineVersion: body.EngineVersion,
			SwarmRole:     body.SwarmRole,
			EnrolledAt:    now,
		})
		if hostnameErr != nil {
			logger.L().Error("reenroll agent", slog.String("err", hostnameErr.Error()))
			http.Error(resp, "internal error", http.StatusInternalServerError)

			return
		}

		logger.L().Info("agent re-enrolled",
			slog.String("agent_id", agentID),
			slog.String("hostname", body.Hostname),
		)
	} else {
		agentID = uuid.New().String()

		insertErr := hdl.queries.InsertAgent(req.Context(), &db.InsertAgentParams{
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
		if insertErr != nil {
			logger.L().Error("insert agent", slog.String("err", insertErr.Error()))
			http.Error(resp, "internal error", http.StatusInternalServerError)

			return
		}

		logger.L().Info("agent enrolled",
			slog.String("agent_id", agentID),
			slog.String("hostname", body.Hostname),
		)
	}

	resp.Header().Set("Content-Type", contentTypeJSON)
	resp.WriteHeader(http.StatusCreated)

	encErr := json.NewEncoder(resp).
		Encode(enrollResponse{AgentID: agentID, Token: rawToken})
	if encErr != nil {
		logger.L().Error("encode enroll response", slog.String("err", encErr.Error()))
	}
}

// List handles GET /api/agents.
func (hdl *Handler) List(resp http.ResponseWriter, req *http.Request) {
	agentRows, err := hdl.queries.ListAgents(req.Context())
	if err != nil {
		logger.L().Error("list agents", slog.String("err", err.Error()))
		http.Error(resp, "internal error", http.StatusInternalServerError)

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

		result = append(result, rec)
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(result)
	if encErr != nil {
		logger.L().Error("encode agents list", slog.String("err", encErr.Error()))
	}
}

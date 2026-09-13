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
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/logger"
)

func (*Server) handleHealthz(resp http.ResponseWriter, _ *http.Request) {
	resp.Header().Set("Content-Type", contentTypeJSON)
	resp.WriteHeader(http.StatusOK)
	_, _ = resp.Write([]byte(`{"status":"ok"}`))
}

func (srv *Server) handleReadyz(resp http.ResponseWriter, _ *http.Request) {
	type auditSinkJSON struct {
		Type        string     `json:"type"`
		Target      string     `json:"target"`
		Healthy     bool       `json:"healthy"`
		LastError   string     `json:"lastError,omitempty"`
		LastAttempt *time.Time `json:"lastAttempt,omitempty"`
		Dropped     int64      `json:"dropped,omitempty"`
	}

	type readyJSON struct {
		Status     string          `json:"status"`
		AuditSinks []auditSinkJSON `json:"auditSinks,omitempty"`
	}

	out := readyJSON{Status: "ready"}

	if srv.sinkStatus != nil {
		for _, status := range srv.sinkStatus.SinkStatus() {
			sink := auditSinkJSON{
				Type:      status.Type,
				Target:    status.Target,
				Healthy:   status.Healthy,
				LastError: status.LastError,
				Dropped:   status.Dropped,
			}
			if !status.LastAttempt.IsZero() {
				attempt := status.LastAttempt
				sink.LastAttempt = &attempt
			}

			out.AuditSinks = append(out.AuditSinks, sink)
		}
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(out)
	if encErr != nil {
		logger.L().Error("encode readyz response", slog.String("err", encErr.Error()))
	}
}

func (*Server) handleMe(resp http.ResponseWriter, req *http.Request) {
	ident, _ := identity.FromContext(req.Context())

	type meJSON struct {
		Subject     string `json:"subject"`
		DisplayName string `json:"displayName"`
		Role        string `json:"role"`
		Source      string `json:"source"`
	}

	out := meJSON{
		Subject:     ident.Actor,
		DisplayName: ident.Actor,
		Role:        string(ident.Role),
		Source:      ident.Source,
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(out)
	if encErr != nil {
		http.Error(resp, "encode error", http.StatusInternalServerError)

		return
	}
}

func (srv *Server) handleServerInfo(resp http.ResponseWriter, _ *http.Request) {
	type tokenInfoJSON struct {
		Name string `json:"name"`
		Role string `json:"role"`
	}

	type serverInfoJSON struct {
		AuthMode           string            `json:"authMode"`
		RoleMap            map[string]string `json:"roleMap,omitempty"`
		APITokens          []tokenInfoJSON   `json:"apiTokens,omitempty"`
		ImagePolicyDefault string            `json:"imagePolicyDefault"`
		RegistryHosts      []string          `json:"registryHosts"`
	}

	out := serverInfoJSON{
		AuthMode:           srv.authCfg.Mode,
		ImagePolicyDefault: srv.imagePolicyDefault,
		RegistryHosts:      srv.registryHosts,
	}

	if srv.authCfg.Mode == config.AuthModeReverseProxy &&
		len(srv.authCfg.ReverseProxy.RoleMap) > 0 {
		out.RoleMap = srv.authCfg.ReverseProxy.RoleMap
	}

	if srv.authCfg.Mode == config.AuthModeAPITokens {
		tokens := make([]tokenInfoJSON, 0, len(srv.authCfg.APITokens))
		for _, t := range srv.authCfg.APITokens {
			tokens = append(tokens, tokenInfoJSON{Name: t.Name, Role: t.Role})
		}

		out.APITokens = tokens
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(out)
	if encErr != nil {
		http.Error(resp, "encode error", http.StatusInternalServerError)

		return
	}
}

// debugEndpointsEnvVar gates the test-only /_debug/audit route. Intentionally not part of
// config.go / RUNHOLD_ env parsing: it must stay off unless a test harness sets it directly.
const debugEndpointsEnvVar = "RUNHOLD_DEBUG_ENDPOINTS"

func debugEndpointsEnabled() bool {
	return os.Getenv(debugEndpointsEnvVar) == "true"
}

func (srv *Server) handleDebugAudit(resp http.ResponseWriter, req *http.Request) {
	now := time.Now().UTC()
	evt := &audit.Event{
		Trigger:    audit.TriggerManual,
		Actor:      "debug",
		TargetType: audit.TargetService,
		TargetID:   "debug-target",
		Action:     "debug_write",
		Result:     audit.ResultSuccess,
		StartedAt:  now,
		EndedAt:    now,
	}

	err := srv.auditor.Record(req.Context(), evt)
	if err != nil {
		http.Error(resp, "failed to record audit event", http.StatusInternalServerError)

		return
	}

	resp.Header().Set("Content-Type", contentTypeJSON)
	resp.WriteHeader(http.StatusCreated)
	_, _ = resp.Write([]byte(`{"status":"ok"}`))
}

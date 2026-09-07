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

// Package configs implements HTTP handlers for /api/configs.
package configs

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/api/consumerview"
	"github.com/leinardi/runhold/internal/api/inspectdispatch"
	"github.com/leinardi/runhold/internal/api/resourceremove"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/consumers"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/dispatchroute"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/protectoverride"
	"github.com/leinardi/runhold/internal/removal"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const contentTypeJSON = "application/json"

// configJSON is the JSON response for a config. Values are never included — metadata only.
type configJSON struct {
	consumerview.Fields

	ConfigID    string           `json:"configId"`
	AgentID     *string          `json:"agentId"`
	Name        string           `json:"name"`
	Labels      *json.RawMessage `json:"labels"`
	CreatedAt   *string          `json:"createdAt"`
	UpdatedAt   *string          `json:"updatedAt"`
	CollectedAt string           `json:"collectedAt"`
}

type configListResponse struct {
	Items []configJSON `json:"items"`
	Total int          `json:"total"`
}

// Handler provides HTTP handlers for /api/configs.
type Handler struct {
	queries    *db.Queries
	projector  *consumers.Projector
	dispatcher resourceremove.Dispatcher
	router     *dispatchroute.Router
	auditor    audit.Auditor
}

// New returns a Handler. projector supplies the v0.6 consumer answers (see internal/consumers).
//
// A config's consumers are the Swarm services declaring it, and that answer is complete by
// construction: Docker config objects are Swarm-only, so nothing outside a service can hold one —
// including a service scaled to zero, which still owns what it declares.
func New(
	queries *db.Queries,
	projector *consumers.Projector,
	disp resourceremove.Dispatcher,
	router *dispatchroute.Router,
	auditor audit.Auditor,
) *Handler {
	return &Handler{
		queries:    queries,
		projector:  projector,
		dispatcher: disp,
		router:     router,
		auditor:    auditor,
	}
}

// consumerFields returns the shared consumer/removal block for one config.
func consumerFields(projection *consumers.Projection, id string) consumerview.Fields {
	rem := removal.SwarmObject()

	verdict, ok := projection.Configs[id]
	if !ok {
		return consumerview.Missing(rem)
	}

	return consumerview.From(verdict, rem)
}

// List handles GET /api/configs.
// Query params: agent_id, limit, offset.
func (hdl *Handler) List(resp http.ResponseWriter, req *http.Request) {
	agentID := apierr.AgentIDParam(req)
	limit, offset := apierr.ParsePagination(req)

	var (
		rows []db.Config
		err  error
	)

	if agentID != "" {
		rows, err = hdl.queries.ListConfigsByAgent(req.Context(), agentID)
	} else {
		rows, err = hdl.queries.ListConfigs(req.Context())
	}

	if err != nil {
		apierr.WriteInternal(resp, "list configs", err)

		return
	}

	total := len(rows)
	page := apierr.Paginate(rows, offset, limit)

	projection, err := hdl.projector.Project(req.Context())
	if err != nil {
		apierr.WriteInternal(resp, "project config consumers", err)

		return
	}

	items := make([]configJSON, 0, len(page))

	for idx := range page {
		fields := consumerFields(projection, page[idx].ConfigID)
		items = append(items, configToJSON(&page[idx], fields))
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(configListResponse{Items: items, Total: total})
	if encErr != nil {
		apierr.WriteInternal(resp, "encode configs list", encErr)
	}
}

// Get handles GET /api/configs/{id}.
func (hdl *Handler) Get(resp http.ResponseWriter, req *http.Request) {
	configID := chi.URLParam(req, "id")

	row, err := hdl.queries.GetConfigByID(req.Context(), configID)
	if err != nil {
		if apierr.IsNotFound(err) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "get config", err)

		return
	}

	projection, err := hdl.projector.Project(req.Context())
	if err != nil {
		apierr.WriteInternal(resp, "project config consumers", err)

		return
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(
		configToJSON(row, consumerFields(projection, row.ConfigID)),
	)
	if encErr != nil {
		apierr.WriteInternal(resp, "encode config", encErr)
	}
}

// Remove handles DELETE /api/configs/{id}.
//
// Admin-gated at the router, and re-validated here: what the client was told about removability
// came from a page that may be minutes old, so the check that governs a destructive action is the
// server's. The config's value is never read — removal needs its ID and nothing else.
func (hdl *Handler) Remove(resp http.ResponseWriter, req *http.Request) {
	configID := chi.URLParam(req, "id")

	row, err := hdl.queries.GetConfigByID(req.Context(), configID)
	if err != nil {
		if apierr.IsNotFound(err) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "get config", err)

		return
	}

	projection, err := hdl.projector.Project(req.Context())
	if err != nil {
		apierr.WriteInternal(resp, "project config consumers", err)

		return
	}

	// Set only when an admin actually overrides the label. It runs on the operation context after
	// every other gate has passed, so a refused removal records nothing.
	var recordOverride func(ctx context.Context) error

	// runhold.prune.protect is a deliberate "do not touch this" from whoever declared the resource.
	// labels.md makes it a block on remove actions that an admin may override for a manual action,
	// and the override must leave a prune.protect_override event behind — otherwise the label's
	// only observable effect is that it can be ignored quietly.
	if protectedByLabel(row.Labels) {
		if !protectoverride.Requested(req) {
			apierr.WriteError(resp, http.StatusConflict, "protected",
				"the config carries the "+labels.KeyPruneProtect+
					" label; pass X-Runhold-Override: true to proceed")

			return
		}

		recordOverride = func(ctx context.Context) error {
			return protectoverride.Record(ctx, hdl.auditor, protectoverride.Target{
				Type: audit.TargetConfig,
				ID:   row.ConfigID,
				Name: row.Name,
			})
		}
	}

	if !resourceremove.GateSafety(resp, consumerFields(projection, row.ConfigID)) {
		return
	}

	// Configs live in the Raft store, so removal runs on a confirmed manager — never on the
	// agent that last reported the row, which may be any node in the cluster.
	agentID, err := hdl.router.SwarmObject()
	if err != nil {
		resourceremove.WriteRouteError(resp, err)

		return
	}

	resourceremove.Dispatch(resp, req, &resourceremove.Request{
		Dispatcher:     hdl.dispatcher,
		RecordOverride: recordOverride,
		AgentID:        agentID,
		Action:         wire.ActionConfigRemove,
		TargetID:       row.ConfigID,
		TargetType:     audit.TargetConfig,
		TargetName:     row.Name,
		PrevState:      buildPrevState(row),
		Forget: func(ctx context.Context) error {
			return hdl.queries.ForgetConfig(ctx, row.ConfigID, row.CollectedAt)
		},
	})
}

// buildPrevState records the config's identity — name and creation time only. Its value is not
// read here and never has been: this package handles metadata, and an audit event is not a place
// to put a secret.
func buildPrevState(row *db.Config) string {
	state, err := json.Marshal(map[string]any{
		"name":      row.Name,
		"createdAt": row.CreatedAt.String,
	})
	if err != nil {
		return ""
	}

	return string(state)
}

// protectedByLabel reports whether a resource's stored label JSON marks it prune-protected.
// Unparseable labels are treated as unprotected — the same reading every other label consumer
// applies — but the removal still has to pass the consumer-safety gate below it.
func protectedByLabel(raw sql.NullString) bool {
	if !raw.Valid || raw.String == "" {
		return false
	}

	var lbls map[string]string

	if json.Unmarshal([]byte(raw.String), &lbls) != nil {
		return false
	}

	return labels.IsProtected(lbls)
}

func configToJSON(row *db.Config, fields consumerview.Fields) configJSON {
	rec := configJSON{
		ConfigID:    row.ConfigID,
		Name:        row.Name,
		CollectedAt: row.CollectedAt,
		Fields:      fields,
	}

	if row.AgentID.Valid {
		rec.AgentID = &row.AgentID.String
	}

	if row.Labels.Valid {
		raw := json.RawMessage(row.Labels.String)
		rec.Labels = &raw
	}

	if row.CreatedAt.Valid {
		rec.CreatedAt = &row.CreatedAt.String
	}

	if row.UpdatedAt.Valid {
		rec.UpdatedAt = &row.UpdatedAt.String
	}

	return rec
}

// Inspect handles GET /api/configs/{id}/inspect.
//
// A read: it returns the daemon's own `docker config inspect` document and changes nothing, so it
// takes no target lease and records no audit event.
//
// Routed to a confirmed manager, like removal: configs live in the Raft store, and the agent that
// last reported the row may be any node in the cluster.
func (hdl *Handler) Inspect(resp http.ResponseWriter, req *http.Request) {
	configID := chi.URLParam(req, "id")

	row, err := hdl.queries.GetConfigByID(req.Context(), configID)
	if err != nil {
		if apierr.IsNotFound(err) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "get config", err)

		return
	}

	agentID, err := hdl.router.SwarmObject()
	if err != nil {
		resourceremove.WriteRouteError(resp, err)

		return
	}

	inspectdispatch.Write(resp, hdl.dispatcher, req, &dispatcher.Options{
		AgentID:    agentID,
		Action:     wire.ActionInspectConfig,
		TargetID:   row.ConfigID,
		TargetType: audit.TargetConfig,
		TargetName: row.Name,
	})
}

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

// Package networks implements HTTP handlers for /api/networks.
package networks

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

type networkJSON struct {
	consumerview.Fields

	NetworkID   string           `json:"networkId"`
	AgentID     *string          `json:"agentId"`
	Name        string           `json:"name"`
	Driver      string           `json:"driver"`
	Scope       string           `json:"scope"`
	IPAM        *json.RawMessage `json:"ipam"`
	Labels      *json.RawMessage `json:"labels"`
	Internal    bool             `json:"internal"`
	Attachable  bool             `json:"attachable"`
	Ingress     bool             `json:"ingress"`
	CollectedAt string           `json:"collectedAt"`
}

type networkListResponse struct {
	Items []networkJSON `json:"items"`
	Total int           `json:"total"`
}

// Handler provides HTTP handlers for /api/networks.
type Handler struct {
	queries    *db.Queries
	projector  *consumers.Projector
	dispatcher resourceremove.Dispatcher
	router     *dispatchroute.Router
	auditor    audit.Auditor
}

// New returns a Handler. projector supplies the v0.6 consumer answers (see internal/consumers);
// dispatcher and router are only used by Remove and may be nil in read-only tests.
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

// consumerFields returns the shared consumer/removal block for one network.
//
// The projection is computed per request rather than cached: it is one transaction over the
// inventory tables, and a cache would have to be invalidated on every snapshot from every agent —
// a stale "safe" is precisely the answer this feature must never give.
func consumerFields(
	projection *consumers.Projection,
	row *db.Network,
) consumerview.Fields {
	rem := removal.Network(row.Name, row.Driver, row.Scope, row.Ingress)

	verdict, ok := projection.Networks[row.NetworkID]
	if !ok {
		return consumerview.Missing(rem)
	}

	return consumerview.From(verdict, rem)
}

// List handles GET /api/networks.
// Query params: agent_id, limit, offset.
func (hdl *Handler) List(resp http.ResponseWriter, req *http.Request) {
	agentID := apierr.AgentIDParam(req)
	limit, offset := apierr.ParsePagination(req)

	var (
		rows []db.Network
		err  error
	)

	if agentID != "" {
		rows, err = hdl.queries.ListNetworksByAgent(req.Context(), agentID)
	} else {
		rows, err = hdl.queries.ListNetworks(req.Context())
	}

	if err != nil {
		apierr.WriteInternal(resp, "list networks", err)

		return
	}

	projection, err := hdl.projector.Project(req.Context())
	if err != nil {
		apierr.WriteInternal(resp, "project network consumers", err)

		return
	}

	total := len(rows)
	page := apierr.Paginate(rows, offset, limit)

	items := make([]networkJSON, 0, len(page))
	for idx := range page {
		items = append(items, networkToJSON(&page[idx], consumerFields(projection, &page[idx])))
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(networkListResponse{Items: items, Total: total})
	if encErr != nil {
		apierr.WriteInternal(resp, "encode networks list", encErr)
	}
}

// Get handles GET /api/networks/{id}.
func (hdl *Handler) Get(resp http.ResponseWriter, req *http.Request) {
	networkID := chi.URLParam(req, "id")

	row, err := hdl.queries.GetNetworkByID(req.Context(), networkID)
	if err != nil {
		if apierr.IsNotFound(err) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "get network", err)

		return
	}

	projection, err := hdl.projector.Project(req.Context())
	if err != nil {
		apierr.WriteInternal(resp, "project network consumers", err)

		return
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(
		networkToJSON(row, consumerFields(projection, row)),
	)
	if encErr != nil {
		apierr.WriteInternal(resp, "encode network", encErr)
	}
}

// Remove handles DELETE /api/networks/{id}.
//
// Admin-gated at the router. Everything the client was told about removability is re-checked here
// against a projection read in this request: the page the operator acted on may be minutes old, and
// the check that governs a destructive action has to be the server's.
func (hdl *Handler) Remove(resp http.ResponseWriter, req *http.Request) {
	networkID := chi.URLParam(req, "id")

	row, err := hdl.queries.GetNetworkByID(req.Context(), networkID)
	if err != nil {
		if apierr.IsNotFound(err) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "get network", err)

		return
	}

	projection, err := hdl.projector.Project(req.Context())
	if err != nil {
		apierr.WriteInternal(resp, "project network consumers", err)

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
				"the network carries the "+labels.KeyPruneProtect+
					" label; pass X-Runhold-Override: true to proceed")

			return
		}

		recordOverride = func(ctx context.Context) error {
			return protectoverride.Record(ctx, hdl.auditor, protectoverride.Target{
				Type: audit.TargetNetwork,
				ID:   row.NetworkID,
				Name: row.Name,
			})
		}
	}

	if !resourceremove.GateSafety(resp, consumerFields(projection, row)) {
		return
	}

	// Routed by scope, not by the row's agent_id: every node in a Swarm reports the same overlay
	// network, so that column names whoever collected last — routinely a worker, which cannot
	// remove a swarm-scoped network.
	agentID, err := hdl.router.Network(row.Scope, row.AgentID.String)
	if err != nil {
		resourceremove.WriteRouteError(resp, err)

		return
	}

	resourceremove.Dispatch(resp, req, &resourceremove.Request{
		Dispatcher:     hdl.dispatcher,
		RecordOverride: recordOverride,
		AgentID:        agentID,
		Action:         wire.ActionNetworkRemove,
		TargetID:       row.NetworkID,
		TargetType:     audit.TargetNetwork,
		TargetName:     row.Name,
		PrevState:      buildPrevState(row),
		Forget: func(ctx context.Context) error {
			return hdl.queries.ForgetNetwork(ctx, row.NetworkID, row.CollectedAt)
		},
	})
}

// buildPrevState records what the network was, so the audit event says what was removed rather
// than only that something with this ID no longer exists.
func buildPrevState(row *db.Network) string {
	state, err := json.Marshal(map[string]any{
		"name":       row.Name,
		"driver":     row.Driver,
		"scope":      row.Scope,
		"internal":   row.Internal,
		"attachable": row.Attachable,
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

func networkToJSON(row *db.Network, fields consumerview.Fields) networkJSON {
	rec := networkJSON{
		Fields:      fields,
		NetworkID:   row.NetworkID,
		Name:        row.Name,
		Driver:      row.Driver,
		Scope:       row.Scope,
		Internal:    row.Internal,
		Attachable:  row.Attachable,
		Ingress:     row.Ingress,
		CollectedAt: row.CollectedAt,
	}

	if row.AgentID.Valid {
		rec.AgentID = &row.AgentID.String
	}

	if row.IPAMJson.Valid {
		raw := json.RawMessage(row.IPAMJson.String)
		rec.IPAM = &raw
	}

	if row.Labels.Valid {
		raw := json.RawMessage(row.Labels.String)
		rec.Labels = &raw
	}

	return rec
}

// Inspect handles GET /api/networks/{id}/inspect.
//
// A read: it returns the daemon's own `docker network inspect` document and changes nothing, so it
// takes no target lease and records no audit event.
//
// Routed by scope for the same reason a removal is. Every node in a Swarm reports the same overlay
// network, so the row's agent_id names whoever collected last; a worker asked about a swarm-scoped
// network can answer, but the answer it gives is its local view of an object the managers own.
func (hdl *Handler) Inspect(resp http.ResponseWriter, req *http.Request) {
	networkID := chi.URLParam(req, "id")

	row, err := hdl.queries.GetNetworkByID(req.Context(), networkID)
	if err != nil {
		if apierr.IsNotFound(err) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "get network", err)

		return
	}

	agentID, err := hdl.router.Network(row.Scope, row.AgentID.String)
	if err != nil {
		resourceremove.WriteRouteError(resp, err)

		return
	}

	inspectdispatch.Write(resp, hdl.dispatcher, req, &dispatcher.Options{
		AgentID:    agentID,
		Action:     wire.ActionInspectNetwork,
		TargetID:   row.NetworkID,
		TargetType: audit.TargetNetwork,
		TargetName: row.Name,
	})
}

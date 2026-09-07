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

// Package secrets implements HTTP handlers for /api/secrets.
// Secret values are NEVER exposed — metadata only.
package secrets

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

// secretJSON is the JSON response for a secret. Values are never included — metadata only.
type secretJSON struct {
	consumerview.Fields

	SecretID    string           `json:"secretId"`
	AgentID     *string          `json:"agentId"`
	Name        string           `json:"name"`
	Labels      *json.RawMessage `json:"labels"`
	CreatedAt   *string          `json:"createdAt"`
	UpdatedAt   *string          `json:"updatedAt"`
	CollectedAt string           `json:"collectedAt"`
}

type secretListResponse struct {
	Items []secretJSON `json:"items"`
	Total int          `json:"total"`
}

// Handler provides HTTP handlers for /api/secrets.
type Handler struct {
	queries    *db.Queries
	projector  *consumers.Projector
	dispatcher resourceremove.Dispatcher
	router     *dispatchroute.Router
	auditor    audit.Auditor
}

// New returns a Handler. projector supplies the v0.6 consumer answers (see internal/consumers).
//
// A secret's consumers are the Swarm services declaring it, and that answer is complete by
// construction: Docker secret objects are Swarm-only, so nothing outside a service can hold one —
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

// consumerFields returns the shared consumer/removal block for one secret.
func consumerFields(projection *consumers.Projection, id string) consumerview.Fields {
	rem := removal.SwarmObject()

	verdict, ok := projection.Secrets[id]
	if !ok {
		return consumerview.Missing(rem)
	}

	return consumerview.From(verdict, rem)
}

// List handles GET /api/secrets.
// Query params: agent_id, limit, offset.
func (hdl *Handler) List(resp http.ResponseWriter, req *http.Request) {
	agentID := apierr.AgentIDParam(req)
	limit, offset := apierr.ParsePagination(req)

	var (
		rows []db.Secret
		err  error
	)

	if agentID != "" {
		rows, err = hdl.queries.ListSecretsByAgent(req.Context(), agentID)
	} else {
		rows, err = hdl.queries.ListSecrets(req.Context())
	}

	if err != nil {
		apierr.WriteInternal(resp, "list secrets", err)

		return
	}

	total := len(rows)
	page := apierr.Paginate(rows, offset, limit)

	projection, err := hdl.projector.Project(req.Context())
	if err != nil {
		apierr.WriteInternal(resp, "project secret consumers", err)

		return
	}

	items := make([]secretJSON, 0, len(page))

	for idx := range page {
		fields := consumerFields(projection, page[idx].SecretID)
		items = append(items, secretToJSON(&page[idx], fields))
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(secretListResponse{Items: items, Total: total})
	if encErr != nil {
		apierr.WriteInternal(resp, "encode secrets list", encErr)
	}
}

// Get handles GET /api/secrets/{id}.
func (hdl *Handler) Get(resp http.ResponseWriter, req *http.Request) {
	secretID := chi.URLParam(req, "id")

	row, err := hdl.queries.GetSecretByID(req.Context(), secretID)
	if err != nil {
		if apierr.IsNotFound(err) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "get secret", err)

		return
	}

	projection, err := hdl.projector.Project(req.Context())
	if err != nil {
		apierr.WriteInternal(resp, "project secret consumers", err)

		return
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(
		secretToJSON(row, consumerFields(projection, row.SecretID)),
	)
	if encErr != nil {
		apierr.WriteInternal(resp, "encode secret", encErr)
	}
}

// Remove handles DELETE /api/secrets/{id}.
//
// Admin-gated at the router, and re-validated here: what the client was told about removability
// came from a page that may be minutes old, so the check that governs a destructive action is the
// server's. The secret's value is never read — removal needs its ID and nothing else.
func (hdl *Handler) Remove(resp http.ResponseWriter, req *http.Request) {
	secretID := chi.URLParam(req, "id")

	row, err := hdl.queries.GetSecretByID(req.Context(), secretID)
	if err != nil {
		if apierr.IsNotFound(err) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "get secret", err)

		return
	}

	projection, err := hdl.projector.Project(req.Context())
	if err != nil {
		apierr.WriteInternal(resp, "project secret consumers", err)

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
				"the secret carries the "+labels.KeyPruneProtect+
					" label; pass X-Runhold-Override: true to proceed")

			return
		}

		recordOverride = func(ctx context.Context) error {
			return protectoverride.Record(ctx, hdl.auditor, protectoverride.Target{
				Type: audit.TargetSecret,
				ID:   row.SecretID,
				Name: row.Name,
			})
		}
	}

	if !resourceremove.GateSafety(resp, consumerFields(projection, row.SecretID)) {
		return
	}

	// Secrets live in the Raft store, so removal runs on a confirmed manager — never on the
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
		Action:         wire.ActionSecretRemove,
		TargetID:       row.SecretID,
		TargetType:     audit.TargetSecret,
		TargetName:     row.Name,
		PrevState:      buildPrevState(row),
		Forget: func(ctx context.Context) error {
			return hdl.queries.ForgetSecret(ctx, row.SecretID, row.CollectedAt)
		},
	})
}

// buildPrevState records the secret's identity — name and creation time only. Its value is not
// read here and never has been: this package handles metadata, and an audit event is not a place
// to put a secret.
func buildPrevState(row *db.Secret) string {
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

func secretToJSON(row *db.Secret, fields consumerview.Fields) secretJSON {
	rec := secretJSON{
		SecretID:    row.SecretID,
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

// Inspect handles GET /api/secrets/{id}/inspect.
//
// A read: it returns the daemon's own `docker secret inspect` document and changes nothing, so it
// takes no target lease and records no audit event.
//
// Routed to a confirmed manager, like removal: secrets live in the Raft store, and the agent that
// last reported the row may be any node in the cluster.
// Metadata only, and not because this handler filters anything: the daemon never returns a
// secret's value on any read path, so the document that comes back is the name, labels, driver and
// timestamps. Runhold does not read, store or export secret values.
func (hdl *Handler) Inspect(resp http.ResponseWriter, req *http.Request) {
	secretID := chi.URLParam(req, "id")

	row, err := hdl.queries.GetSecretByID(req.Context(), secretID)
	if err != nil {
		if apierr.IsNotFound(err) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "get secret", err)

		return
	}

	agentID, err := hdl.router.SwarmObject()
	if err != nil {
		resourceremove.WriteRouteError(resp, err)

		return
	}

	inspectdispatch.Write(resp, hdl.dispatcher, req, &dispatcher.Options{
		AgentID:    agentID,
		Action:     wire.ActionInspectSecret,
		TargetID:   row.SecretID,
		TargetType: audit.TargetSecret,
		TargetName: row.Name,
	})
}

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

// Package volumes implements HTTP handlers for /api/volumes.
package volumes

import (
	"context"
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

// queryAgentID is the query parameter naming the node a volume lives on, spelled as the OpenAPI
// contract spells it. Reads accept the legacy agent_id spelling too (see apierr.AgentIDParam);
// removal does not, because there is no legacy caller of an endpoint that did not exist before.
const queryAgentID = "agentId"

type volumeJSON struct {
	consumerview.Fields

	VolumeName string  `json:"volumeName"`
	AgentID    *string `json:"agentId"`
	Driver     string  `json:"driver"`
	Scope      string  `json:"scope"`
	// mountPoint, not mountpoint: the OpenAPI Volume schema, the generated TS types and
	// ResourcesPage.vue all spell it camelCase. The mismatch made the column render "—"
	// against a real controller while working in demo mode, which is why it went unnoticed.
	Mountpoint  *string          `json:"mountPoint"`
	Labels      *json.RawMessage `json:"labels"`
	Options     *json.RawMessage `json:"options"`
	CollectedAt string           `json:"collectedAt"`

	// LastSeenUsedAt, Protected and ReclaimCandidate are volume-only: reclaim candidacy is a
	// judgement about storage that has sat unused, which has no analog for the other kinds.
	LastSeenUsedAt   *string `json:"lastSeenUsedAt"`
	Protected        bool    `json:"protected"`
	ReclaimCandidate bool    `json:"reclaimCandidate"`
}

type volumeListResponse struct {
	Items []volumeJSON `json:"items"`
	Total int          `json:"total"`
}

// Handler provides HTTP handlers for /api/volumes.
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

// volumeVerdict looks up one volume's answer. Identity is (volumeName, agentId) — the same name can
// exist independently on every node, so a bare name would collide across agents.
func volumeVerdict(
	projection *consumers.Projection,
	row *db.Volume,
) (consumers.VolumeVerdict, removal.Verdict) {
	rem := removal.Volume(row.Driver, row.Scope)

	verdict, ok := projection.Volumes[consumers.VolumeKey{
		VolumeName: row.VolumeName,
		AgentID:    row.AgentID.String,
	}]
	if !ok {
		verdict = consumers.VolumeVerdict{Verdict: consumerview.MissingVerdict()}
	}

	return verdict, rem
}

// List handles GET /api/volumes.
// Query params: agent_id, limit, offset.
func (hdl *Handler) List(resp http.ResponseWriter, req *http.Request) {
	agentID := apierr.AgentIDParam(req)
	limit, offset := apierr.ParsePagination(req)

	var (
		rows []db.Volume
		err  error
	)

	if agentID != "" {
		rows, err = hdl.queries.ListVolumesByAgent(req.Context(), agentID)
	} else {
		rows, err = hdl.queries.ListVolumes(req.Context())
	}

	if err != nil {
		apierr.WriteInternal(resp, "list volumes", err)

		return
	}

	projection, err := hdl.projector.Project(req.Context())
	if err != nil {
		apierr.WriteInternal(resp, "project volume consumers", err)

		return
	}

	total := len(rows)
	page := apierr.Paginate(rows, offset, limit)

	items := make([]volumeJSON, 0, len(page))

	for idx := range page {
		verdict, rem := volumeVerdict(projection, &page[idx])
		items = append(items, volumeToJSON(&page[idx], &verdict, rem))
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(volumeListResponse{Items: items, Total: total})
	if encErr != nil {
		apierr.WriteInternal(resp, "encode volumes list", encErr)
	}
}

// Get handles GET /api/volumes/{name}.
// Query param: agent_id (optional).
func (hdl *Handler) Get(resp http.ResponseWriter, req *http.Request) {
	volumeName := chi.URLParam(req, "name")
	agentID := apierr.AgentIDParam(req)

	row, err := hdl.queries.GetVolumeByNameAndAgent(req.Context(), volumeName, agentID)
	if err != nil {
		if apierr.IsNotFound(err) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "get volume", err)

		return
	}

	projection, err := hdl.projector.Project(req.Context())
	if err != nil {
		apierr.WriteInternal(resp, "project volume consumers", err)

		return
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	verdict, rem := volumeVerdict(projection, row)

	encErr := json.NewEncoder(resp).Encode(volumeToJSON(row, &verdict, rem))
	if encErr != nil {
		apierr.WriteInternal(resp, "encode volume", encErr)
	}
}

// Remove handles DELETE /api/volumes/{name}.
//
// agentId is required. A volume name identifies a volume only together with the node it lives on —
// the same name routinely exists on several nodes with entirely different data — so a request that
// does not say which node it means is rejected rather than resolved to whichever row happens to
// match first. Guessing here would destroy the wrong machine's data.
func (hdl *Handler) Remove(resp http.ResponseWriter, req *http.Request) {
	volumeName := chi.URLParam(req, "name")

	agentID := req.URL.Query().Get(queryAgentID)
	if agentID == "" {
		apierr.WriteError(resp, http.StatusBadRequest, "agent_id_required",
			"agentId is required: a volume name identifies a volume only together with its node")

		return
	}

	row, err := hdl.queries.GetVolumeByNameAndAgent(req.Context(), volumeName, agentID)
	if err != nil {
		if apierr.IsNotFound(err) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "get volume", err)

		return
	}

	projection, err := hdl.projector.Project(req.Context())
	if err != nil {
		apierr.WriteInternal(resp, "project volume consumers", err)

		return
	}

	verdict, rem := volumeVerdict(projection, row)

	// Set only when an admin actually overrides the label. It runs on the operation context after
	// every other gate has passed, so a refused removal records nothing.
	var recordOverride func(ctx context.Context) error

	// The prune-protect label is a deliberate "do not touch this" from whoever declared the volume.
	// An admin may override it for a manual removal, and that override is itself audited — the
	// event is what makes overriding a decision on the record rather than a silent bypass.
	if verdict.Protected {
		if !protectoverride.Requested(req) {
			apierr.WriteError(resp, http.StatusConflict, "protected",
				"the volume carries the "+labels.KeyPruneProtect+
					" label; pass X-Runhold-Override: true to proceed")

			return
		}

		recordOverride = func(ctx context.Context) error {
			return protectoverride.Record(ctx, hdl.auditor, protectoverride.Target{
				Type:   audit.TargetVolume,
				ID:     volumeTargetID(row.AgentID.String, row.VolumeName),
				Name:   row.VolumeName,
				NodeID: hdl.nodeIDForAgent(ctx, row.AgentID.String),
			})
		}
	}

	if !resourceremove.GateSafety(resp, consumerview.From(verdict.Verdict, rem)) {
		return
	}

	// Volumes are node-qualified, so there is no scope decision: removal runs on the owning agent,
	// which the caller has just named explicitly.
	target, err := hdl.router.Volume(row.AgentID.String)
	if err != nil {
		resourceremove.WriteRouteError(resp, err)

		return
	}

	resourceremove.Dispatch(resp, req, &resourceremove.Request{
		Dispatcher:     hdl.dispatcher,
		RecordOverride: recordOverride,
		AgentID:        target,
		Action:         wire.ActionVolumeRemove,
		// The leased and audited identity is node-qualified; the agent is asked for the bare name.
		// The dispatch lease and the quarantine are both keyed on (target_type, target_id), so a
		// bare name would make two nodes' volumes called "data" one target: removing one would
		// refuse the other as busy, and acknowledging either quarantine would unblock both.
		TargetID:     volumeTargetID(row.AgentID.String, row.VolumeName),
		WireTargetID: row.VolumeName,
		TargetType:   audit.TargetVolume,
		TargetName:   row.VolumeName,
		NodeID:       hdl.nodeIDForAgent(req.Context(), row.AgentID.String),
		PrevState:    buildPrevState(row),
		Forget: func(ctx context.Context) error {
			return hdl.queries.DeleteVolumeByNameAndAgent(ctx, &db.DeleteVolumeByNameAndAgentParams{
				VolumeName: row.VolumeName,
				AgentID:    row.AgentID.String,
			})
		},
	})
}

// volumeTargetSeparator joins the two halves of a volume's identity.
//
// Not a slash. This string becomes action_quarantines.target_id, and the only way to clear a
// quarantine is POST /api/quarantines/{targetType}/{targetId}/acknowledge, whose {targetId} matches
// a single path segment — so a slash would produce a quarantine no API call could address, and a
// volume blocked from removal until someone edited the database. A colon cannot appear in either
// half: agent IDs are UUIDs and Docker volume names match [a-zA-Z0-9][a-zA-Z0-9_.-]*.
const volumeTargetSeparator = ":"

// volumeTargetID is a volume's cluster-wide identity for the action-lifecycle tables and the audit
// row: the owning agent and the name, which is the only pair that is unique. The bare name is not —
// the same name routinely names different data on different nodes.
func volumeTargetID(agentID, volumeName string) string {
	return agentID + volumeTargetSeparator + volumeName
}

// Inspect handles GET /api/volumes/{name}/inspect.
//
// agentId is required, exactly as it is for removal and for the same reason: a volume name
// identifies a volume only together with the node it lives on, and inspecting whichever row
// matched first would describe another machine's data under this one's name.
//
// A read: it returns the daemon's own `docker volume inspect` document, takes no target lease and
// records no audit event.
func (hdl *Handler) Inspect(resp http.ResponseWriter, req *http.Request) {
	volumeName := chi.URLParam(req, "name")

	agentID := req.URL.Query().Get(queryAgentID)
	if agentID == "" {
		apierr.WriteError(resp, http.StatusBadRequest, "agent_id_required",
			"agentId is required: a volume name identifies a volume only together with its node")

		return
	}

	row, err := hdl.queries.GetVolumeByNameAndAgent(req.Context(), volumeName, agentID)
	if err != nil {
		if apierr.IsNotFound(err) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "get volume", err)

		return
	}

	target, err := hdl.router.Volume(row.AgentID.String)
	if err != nil {
		resourceremove.WriteRouteError(resp, err)

		return
	}

	inspectdispatch.Write(resp, hdl.dispatcher, req, &dispatcher.Options{
		AgentID: target,
		Action:  wire.ActionInspectVolume,
		// Node-qualified for the dispatcher, bare for the agent — the same split removal uses, so
		// two nodes' volumes called "data" stay two targets rather than one.
		TargetID:     volumeTargetID(row.AgentID.String, row.VolumeName),
		WireTargetID: row.VolumeName,
		TargetType:   audit.TargetVolume,
		TargetName:   row.VolumeName,
		NodeID:       hdl.nodeIDForAgent(req.Context(), row.AgentID.String),
	})
}

// nodeIDForAgent resolves the node an agent is bound to, so the audit event can say which machine
// the data was removed from. Best-effort: an unresolvable node leaves the field empty rather than
// failing a removal that is otherwise fully authorized.
func (hdl *Handler) nodeIDForAgent(ctx context.Context, agentID string) string {
	if agentID == "" {
		return ""
	}

	node, err := hdl.queries.GetNodeByAgentID(ctx, agentID)
	if err != nil {
		return ""
	}

	return node.NodeID
}

// buildPrevState records what the volume was. The mount point matters most: it is the one field
// that says where the data actually lived, and it is unrecoverable once the volume is gone.
func buildPrevState(row *db.Volume) string {
	state, err := json.Marshal(map[string]any{
		"volumeName": row.VolumeName,
		"driver":     row.Driver,
		"scope":      row.Scope,
		"mountPoint": row.Mountpoint.String,
		"agentId":    row.AgentID.String,
	})
	if err != nil {
		return ""
	}

	return string(state)
}

func volumeToJSON(
	row *db.Volume,
	verdict *consumers.VolumeVerdict,
	rem removal.Verdict,
) volumeJSON {
	rec := volumeJSON{
		VolumeName:       row.VolumeName,
		Driver:           row.Driver,
		Scope:            row.Scope,
		CollectedAt:      row.CollectedAt,
		Fields:           consumerview.From(verdict.Verdict, rem),
		Protected:        verdict.Protected,
		ReclaimCandidate: verdict.ReclaimCandidate,
	}

	if verdict.LastSeenUsedAt != "" {
		rec.LastSeenUsedAt = &verdict.LastSeenUsedAt
	}

	if row.AgentID.Valid {
		rec.AgentID = &row.AgentID.String
	}

	if row.Mountpoint.Valid {
		rec.Mountpoint = &row.Mountpoint.String
	}

	if row.Labels.Valid {
		raw := json.RawMessage(row.Labels.String)
		rec.Labels = &raw
	}

	if row.Options.Valid {
		raw := json.RawMessage(row.Options.String)
		rec.Options = &raw
	}

	return rec
}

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

// Package services implements HTTP handlers for /api/services.
package services

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/maintenance"
)

const contentTypeJSON = "application/json"

type serviceJSON struct {
	ServiceID       string           `json:"serviceId"`
	AgentID         *string          `json:"agentId"`
	Name            string           `json:"name"`
	Mode            string           `json:"mode"`
	ReplicasDesired *int64           `json:"replicasDesired"`
	ReplicasRunning *int64           `json:"replicasRunning"`
	ImageRef        string           `json:"imageRef"`
	ImageDigest     *string          `json:"imageDigest"`
	UpdateState     *string          `json:"updateState,omitempty"`
	PolicySource    *string          `json:"policySource,omitempty"`
	Reason          *string          `json:"reason,omitempty"`
	Decision        *string          `json:"decision,omitempty"`
	Forensics       *forensicsJSON   `json:"forensics,omitempty"`
	Stack           *string          `json:"stack"`
	Ports           *json.RawMessage `json:"ports"`
	Labels          *json.RawMessage `json:"labels"`
	CollectedAt     string           `json:"collectedAt"`
}

// forensicsJSON backs the ForensicsPanel.vue shape.
type forensicsJSON struct {
	DeclaredRef    string        `json:"declaredRef"`
	ResolvedDigest string        `json:"resolvedDigest"`
	PreviousImage  *string       `json:"previousImage,omitempty"`
	UpdateState    *string       `json:"updateState,omitempty"`
	UpdateMsg      *string       `json:"updateMsg,omitempty"`
	Decision       *string       `json:"decision,omitempty"`
	LastStart      *string       `json:"lastStart,omitempty"`
	LastEnd        *string       `json:"lastEnd,omitempty"`
	Rollback       bool          `json:"rollback"`
	RollbackPhase  *string       `json:"rollbackPhase,omitempty"`
	Failures       []failureJSON `json:"failures,omitempty"`
}

type failureJSON struct {
	Task   string `json:"task"`
	Node   string `json:"node"`
	Reason string `json:"reason"`
}

type serviceListResponse struct {
	Items []serviceJSON `json:"items"`
	Total int           `json:"total"`
}

type refreshRunJSON struct {
	ID            string  `json:"id"`
	ServiceID     string  `json:"serviceId"`
	ImageRef      string  `json:"imageRef"`
	OldDigest     *string `json:"oldDigest,omitempty"`
	NewDigest     *string `json:"newDigest,omitempty"`
	Outcome       string  `json:"outcome"`
	Decision      string  `json:"decision"`
	FailureClass  *string `json:"failureClass,omitempty"`
	FailureDetail *string `json:"failureDetail,omitempty"`
	Actor         string  `json:"actor"`
	StartedAt     string  `json:"startedAt"`
	FinishedAt    *string `json:"finishedAt,omitempty"`
}

// imageChecker is the subset of imagecheck.Engine used by RefreshDigest.
type imageChecker interface {
	Check(ctx context.Context, svc *db.Service) (imagecheck.Result, error)
	// CheckForce is like Check but bypasses pin/semver/monitor early exits so force
	// refresh (X-Runhold-Override) can reach the registry for pinned/monitor services.
	CheckForce(ctx context.Context, svc *db.Service) (imagecheck.Result, error)
	// Defaults returns the controller-wide policy defaults for label resolution.
	Defaults() labels.Defaults
}

// Handler provides HTTP handlers for /api/services.
type Handler struct {
	queries    *db.Queries
	dispatcher *dispatcher.Dispatcher
	checker    imageChecker
	bus        *eventbus.Bus
	refresher  *maintenance.Refresher
}

// New returns a Handler. RefreshDigest delegates its eligibility check and dispatch to a
// maintenance.Refresher built from the same checker/dispatcher/bus, so the manual HTTP trigger and
// the v0.4a scheduler share one code path.
func New(
	queries *db.Queries,
	disp *dispatcher.Dispatcher,
	checker imageChecker,
	bus *eventbus.Bus,
) *Handler {
	return &Handler{
		queries:    queries,
		dispatcher: disp,
		checker:    checker,
		bus:        bus,
		refresher:  maintenance.NewRefresher(queries, checker, disp, bus),
	}
}

// List handles GET /api/services.
// Query params: stack, limit, offset.
func (hdl *Handler) List(resp http.ResponseWriter, req *http.Request) {
	stack := req.URL.Query().Get("stack")
	limit, offset := apierr.ParsePagination(req)

	var (
		rows []db.Service
		err  error
	)

	if stack != "" {
		rows, err = hdl.queries.ListServicesByStack(req.Context(), stack)
	} else {
		rows, err = hdl.queries.ListServices(req.Context())
	}

	if err != nil {
		apierr.WriteInternal(resp, "list services", err)

		return
	}

	checksByRef, checksErr := hdl.loadChecksByRef(req.Context())
	if checksErr != nil {
		apierr.WriteInternal(resp, "list image checks", checksErr)

		return
	}

	total := len(rows)
	page := apierr.Paginate(rows, offset, limit)

	items := make([]serviceJSON, 0, len(page))
	for idx := range page {
		items = append(items, serviceToJSON(&page[idx], checksByRef, hdl.checkerDefaults()))
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(serviceListResponse{Items: items, Total: total})
	if encErr != nil {
		apierr.WriteInternal(resp, "encode services list", encErr)
	}
}

// Get handles GET /api/services/{id}.
func (hdl *Handler) Get(resp http.ResponseWriter, req *http.Request) {
	serviceID := chi.URLParam(req, "id")

	row, err := hdl.queries.GetServiceByID(req.Context(), serviceID)
	if err != nil {
		if apierr.IsNotFound(err) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "get service", err)

		return
	}

	checksByRef, checksErr := hdl.loadChecksByRef(req.Context())
	if checksErr != nil {
		apierr.WriteInternal(resp, "get image check", checksErr)

		return
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(serviceToJSON(row, checksByRef, hdl.checkerDefaults()))
	if encErr != nil {
		apierr.WriteInternal(resp, "encode service", encErr)
	}
}

// loadChecksByRef returns a map of imageRef → most-recent ImageCheck using the cached
// image_checks table. Platform-level rows for the same ref are collapsed to one entry
// (the first returned, which is ordered by last_check_at desc in the query).
//
//nolint:funcorder // helper immediately precedes the exported methods it serves
func (hdl *Handler) loadChecksByRef(ctx context.Context) (map[string]db.ImageCheck, error) {
	checks, err := hdl.queries.ListImageChecks(ctx)
	if err != nil {
		return nil, fmt.Errorf("list image checks: %w", err)
	}

	result := make(map[string]db.ImageCheck, len(checks))

	for idx := range checks {
		chk := checks[idx]
		if _, exists := result[chk.ImageRef]; !exists {
			result[chk.ImageRef] = chk
		}
	}

	return result, nil
}

// RefreshHistory returns the digest-refresh operation history for a service.
func (hdl *Handler) RefreshHistory(resp http.ResponseWriter, req *http.Request) {
	serviceID := chi.URLParam(req, "id")

	runs, err := hdl.queries.ListImageUpdateRunsByService(req.Context(), serviceID)
	if err != nil {
		apierr.WriteInternalError(resp, err)

		return
	}

	items := make([]refreshRunJSON, 0, len(runs))
	for idx := range runs {
		items = append(items, refreshRunToJSON(&runs[idx]))
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(struct {
		Items []refreshRunJSON `json:"items"`
		Total int              `json:"total"`
	}{Items: items, Total: len(items)})
	if encErr != nil {
		logger.L().Warn("encode refresh history response", slog.String("err", encErr.Error()))
	}
}

func (hdl *Handler) checkerDefaults() labels.Defaults {
	if hdl.checker == nil {
		return labels.Defaults{}
	}

	return hdl.checker.Defaults()
}

func serviceToJSON(
	row *db.Service,
	checksByRef map[string]db.ImageCheck,
	defaults labels.Defaults,
) serviceJSON {
	rec := serviceJSON{
		ServiceID:   row.ServiceID,
		Name:        row.Name,
		Mode:        row.Mode,
		ImageRef:    row.ImageRef,
		CollectedAt: row.CollectedAt,
	}

	if row.AgentID.Valid {
		rec.AgentID = &row.AgentID.String
	}

	if row.ReplicasDesired.Valid {
		rec.ReplicasDesired = &row.ReplicasDesired.Int64
	}

	if row.ReplicasRunning.Valid {
		rec.ReplicasRunning = &row.ReplicasRunning.Int64
	}

	if row.ImageDigest.Valid {
		rec.ImageDigest = &row.ImageDigest.String
	}

	if row.Stack.Valid {
		rec.Stack = &row.Stack.String
	}

	if row.Ports.Valid {
		raw := json.RawMessage(row.Ports.String)
		rec.Ports = &raw
	}

	if row.Labels.Valid {
		raw := json.RawMessage(row.Labels.String)
		rec.Labels = &raw
	}

	chk, hasCheck := checksByRef[row.ImageRef]

	var chkPtr *db.ImageCheck

	if hasCheck {
		chkPtr = &chk
	}

	state, polSrc, rsn := serviceImageState(row, chkPtr, defaults)

	if state != "" {
		rec.UpdateState = &state
		dec := string(imagecheck.DecisionForState(state, rsn))
		rec.Decision = &dec
	}

	if polSrc != "" {
		rec.PolicySource = &polSrc
	}

	if rsn != "" {
		rec.Reason = &rsn
	}

	rec.Forensics = serviceForensics(row, chkPtr, state)

	return rec
}

// serviceImageState derives (updateState, policySource) from a service row and its
// latest cached image check. Returns empty strings when state cannot be determined.
func serviceImageState(
	svc *db.Service,
	chk *db.ImageCheck,
	defaults labels.Defaults,
) (state, policySource, reason string) {
	parsed, parseErr := image.Parse(svc.ImageRef)
	if parseErr == nil {
		if image.IsDigestPinned(parsed) {
			return imagecheck.StatePinned, string(labels.SourceInferred),
				"image is digest-pinned with an immutable reference"
		}

		if image.IsSemverPinned(parsed) {
			return imagecheck.StateSemverPinned, string(labels.SourceInferred),
				fmt.Sprintf(
					"%q is a semver-pinned tag; same-reference digest refresh not applicable",
					parsed.Tag,
				)
		}
	}

	var lblMap map[string]string

	if svc.Labels.Valid {
		_ = json.Unmarshal([]byte(svc.Labels.String), &lblMap)
	}

	pol := labels.Read(lblMap, defaults)
	polSrc := string(pol.UpdateSource)

	if pol.Update == labels.UpdateMonitorOnly {
		return imagecheck.StateMonitor, polSrc, "monitor-only policy; showing status without updating"
	}

	if pol.Update == labels.UpdateDisabled {
		return imagecheck.StateMonitor, polSrc, "update checks disabled by runhold.update=disabled label"
	}

	if chk == nil {
		return "", polSrc, ""
	}

	if chk.FailureClass.Valid && chk.FailureClass.String != "" {
		fc := chk.FailureClass.String

		return imagecheck.FailureState(fc), polSrc, imagecheck.FailureReason(fc)
	}

	if chk.RemoteDigest.Valid && chk.RemoteDigest.String != "" {
		runningDigest := ""

		if svc.ImageDigest.Valid {
			runningDigest = svc.ImageDigest.String
		}

		if runningDigest != "" && runningDigest == chk.RemoteDigest.String {
			return imagecheck.StateCurrent, polSrc, "running digest matches remote digest; image is up to date"
		}

		return imagecheck.StateUpdateAvailable, polSrc,
			fmt.Sprintf(
				"%q is a floating tag; remote digest differs from running digest",
				svc.ImageRef,
			)
	}

	return "", polSrc, ""
}

func serviceForensics(svc *db.Service, chk *db.ImageCheck, updateState string) *forensicsJSON {
	foren := &forensicsJSON{
		DeclaredRef: svc.ImageRef,
	}

	if svc.ImageDigest.Valid {
		foren.ResolvedDigest = svc.ImageDigest.String
	}

	if updateState != "" {
		foren.UpdateState = &updateState

		rsn := ""
		if chk != nil && chk.FailureDetail.Valid {
			rsn = chk.FailureDetail.String
		}

		dec := string(imagecheck.DecisionForState(updateState, rsn))
		foren.Decision = &dec
	}

	if chk != nil && chk.FailureDetail.Valid && chk.FailureDetail.String != "" {
		detail := chk.FailureDetail.String
		foren.UpdateMsg = &detail
	}

	return foren
}

func refreshRunDecision(outcome string) string {
	switch outcome {
	case outcomeApplied:
		return string(imagecheck.DecisionApplied)
	case outcomeFailed:
		return string(imagecheck.DecisionUnknown)
	default: // skipped
		return string(imagecheck.DecisionSkipped)
	}
}

func refreshRunToJSON(run *db.ImageUpdateHistory) refreshRunJSON {
	rec := refreshRunJSON{
		ID:        run.ID,
		ServiceID: run.ServiceID,
		ImageRef:  run.ImageRef,
		Outcome:   run.Outcome,
		Decision:  refreshRunDecision(run.Outcome),
		Actor:     run.Actor,
		StartedAt: formatUnixSec(run.StartedAt),
	}

	if run.OldDigest.Valid {
		rec.OldDigest = &run.OldDigest.String
	}

	if run.NewDigest.Valid {
		rec.NewDigest = &run.NewDigest.String
	}

	if run.FailureClass.Valid {
		rec.FailureClass = &run.FailureClass.String
	}

	if run.FailureDetail.Valid {
		rec.FailureDetail = &run.FailureDetail.String
	}

	if run.FinishedAt.Valid {
		ts := formatUnixSec(run.FinishedAt.Int64)
		rec.FinishedAt = &ts
	}

	return rec
}

func formatUnixSec(unixSec int64) string {
	return time.Unix(unixSec, 0).UTC().Format(time.RFC3339)
}

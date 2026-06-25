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

// Package images provides HTTP handlers for image-check endpoints.
package images

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/labels"
)

const contentTypeJSON = "application/json"

// Checker is the subset of imagecheck.Engine used by this handler.
type Checker interface {
	Check(ctx context.Context, svc *db.Service) (imagecheck.Result, error)
	CheckAll(ctx context.Context) (imagecheck.Summary, error)
}

// Handler handles image-check HTTP requests.
type Handler struct {
	queries *db.Queries
	engine  Checker
}

// New creates a Handler.
func New(queries *db.Queries, engine Checker) *Handler {
	return &Handler{queries: queries, engine: engine}
}

// CheckAll handles POST /api/images/check — sweeps all services.
func (hdl *Handler) CheckAll(resp http.ResponseWriter, req *http.Request) {
	summary, err := hdl.engine.CheckAll(req.Context())
	if err != nil {
		apierr.WriteInternal(resp, "image check all", err)

		return
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(summaryToJSON(summary))
	if encErr != nil {
		apierr.WriteInternal(resp, "encode summary", encErr)
	}
}

// CheckService handles POST /api/services/{id}/check — checks one service.
func (hdl *Handler) CheckService(resp http.ResponseWriter, req *http.Request) {
	serviceID := chi.URLParam(req, "id")

	svc, err := hdl.queries.GetServiceByID(req.Context(), serviceID)
	if err != nil {
		if apierr.IsNotFound(err) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "get service", err)

		return
	}

	result, err := hdl.engine.Check(req.Context(), svc)
	if err != nil {
		apierr.WriteInternal(resp, "image check", err)

		return
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(resultToJSON(&result))
	if encErr != nil {
		apierr.WriteInternal(resp, "encode result", encErr)
	}
}

type resultJSON struct {
	ServiceID     string `json:"serviceId"`
	ServiceName   string `json:"serviceName"`
	ImageRef      string `json:"imageRef"`
	Platform      string `json:"platform"`
	UpdateState   string `json:"updateState"`
	PolicySource  string `json:"policySource"`
	RemoteDigest  string `json:"remoteDigest,omitempty"`
	IndexDigest   string `json:"indexDigest,omitempty"`
	FailureClass  string `json:"failureClass,omitempty"`
	FailureDetail string `json:"failureDetail,omitempty"`
}

type summaryJSON struct {
	Checked         int          `json:"checked"`
	Current         int          `json:"current"`
	UpdateAvailable int          `json:"updateAvailable"`
	AuthFailed      int          `json:"authFailed"`
	Pinned          int          `json:"pinned"`
	Monitor         int          `json:"monitor"`
	Results         []resultJSON `json:"results"`
}

func resultToJSON(res *imagecheck.Result) resultJSON {
	return resultJSON{
		ServiceID:     res.ServiceID,
		ServiceName:   res.ServiceName,
		ImageRef:      res.ImageRef,
		Platform:      res.Platform,
		UpdateState:   res.UpdateState,
		PolicySource:  res.PolicySource,
		RemoteDigest:  res.RemoteDigest,
		IndexDigest:   res.IndexDigest,
		FailureClass:  res.FailureClass,
		FailureDetail: res.FailureDetail,
	}
}

func summaryToJSON(sum imagecheck.Summary) summaryJSON {
	items := make([]resultJSON, 0, len(sum.Results))

	for idx := range sum.Results {
		items = append(items, resultToJSON(&sum.Results[idx]))
	}

	return summaryJSON{
		Checked:         sum.Checked,
		Current:         sum.Current,
		UpdateAvailable: sum.UpdateAvailable,
		AuthFailed:      sum.AuthFailed,
		Pinned:          sum.Pinned,
		Monitor:         sum.Monitor,
		Results:         items,
	}
}

// imageJSON is the JSON shape of a tracked-image aggregate row (GET /api/images).
type imageJSON struct {
	ImageRef         string   `json:"imageRef"`
	Registry         string   `json:"registry"`
	Repository       string   `json:"repository"`
	Tag              *string  `json:"tag,omitempty"`
	RunningDigest    *string  `json:"runningDigest,omitempty"`
	RemoteDigest     *string  `json:"remoteDigest,omitempty"`
	IndexDigest      *string  `json:"indexDigest,omitempty"`
	Platforms        []string `json:"platforms"`
	UpdateState      *string  `json:"updateState,omitempty"`
	PolicySource     *string  `json:"policySource,omitempty"`
	FailureClass     *string  `json:"failureClass,omitempty"`
	FailureDetail    *string  `json:"failureDetail,omitempty"`
	LastCheckAt      *string  `json:"lastCheckAt,omitempty"`
	UsedByServices   []string `json:"usedByServices"`
	UsedByContainers []string `json:"usedByContainers"`
}

type imageListResponse struct {
	Items []imageJSON `json:"items"`
	Total int         `json:"total"`
}

// List returns one aggregate row per distinct image reference tracked across services and containers.
func (hdl *Handler) List(resp http.ResponseWriter, req *http.Request) {
	limit, offset := apierr.ParsePagination(req)

	items, err := hdl.listImages(req.Context())
	if err != nil {
		apierr.WriteInternal(resp, "list images", err)

		return
	}

	total := len(items)
	page := apierr.Paginate(items, offset, limit)

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(imageListResponse{Items: page, Total: total})
	if encErr != nil {
		apierr.WriteInternal(resp, "encode images", encErr)
	}
}

// Get returns the aggregate row for the image reference captured from the wildcard path segment.
func (hdl *Handler) Get(resp http.ResponseWriter, req *http.Request) {
	ref := chi.URLParam(req, "*")

	items, err := hdl.listImages(req.Context())
	if err != nil {
		apierr.WriteInternal(resp, "get image", err)

		return
	}

	for idx := range items {
		if items[idx].ImageRef == ref {
			resp.Header().Set("Content-Type", contentTypeJSON)

			encErr := json.NewEncoder(resp).Encode(items[idx])
			if encErr != nil {
				apierr.WriteInternal(resp, "encode image", encErr)
			}

			return
		}
	}

	apierr.WriteNotFound(resp)
}

func (hdl *Handler) listImages(ctx context.Context) ([]imageJSON, error) {
	checks, err := hdl.queries.ListImageChecks(ctx)
	if err != nil {
		return nil, fmt.Errorf("list image checks: %w", err)
	}

	services, err := hdl.queries.ListServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list services: %w", err)
	}

	containers, err := hdl.queries.ListContainers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}

	return buildImageAggregates(checks, services, containers), nil
}

//nolint:gocyclo,cyclop // inherent: service loop + container loop + check loop + state derivation loop
func buildImageAggregates(
	checks []db.ImageCheck,
	services []db.Service,
	containers []db.Container,
) []imageJSON {
	agg := make(map[string]*imageJSON)

	for idx := range services {
		svc := &services[idx]
		img := getOrCreateAggregate(agg, svc.ImageRef)
		img.UsedByServices = append(img.UsedByServices, svc.ServiceID)

		if img.RunningDigest == nil && svc.ImageDigest.Valid && svc.ImageDigest.String != "" {
			digest := svc.ImageDigest.String
			img.RunningDigest = &digest
		}
	}

	for idx := range containers {
		cnt := &containers[idx]
		img := getOrCreateAggregate(agg, cnt.ImageRef)
		img.UsedByContainers = append(img.UsedByContainers, cnt.ContainerID)

		if img.RunningDigest == nil && cnt.ImageDigest.Valid && cnt.ImageDigest.String != "" {
			digest := cnt.ImageDigest.String
			img.RunningDigest = &digest
		}
	}

	checkByRef := make(map[string][]db.ImageCheck, len(checks))
	for idx := range checks {
		imageRef := checks[idx].ImageRef
		checkByRef[imageRef] = append(checkByRef[imageRef], checks[idx])
	}

	for imageRef, refChecks := range checkByRef {
		img := getOrCreateAggregate(agg, imageRef)
		applyCheckData(img, refChecks)
	}

	for idx := range services {
		svc := &services[idx]
		img := agg[svc.ImageRef]

		if img == nil {
			continue
		}

		state, src := deriveImageStateForService(img, svc)
		if state != "" &&
			imageStatePriority(state) > imageStatePriority(ptrOrEmpty(img.UpdateState)) {
			stateCopy := state
			img.UpdateState = &stateCopy
			img.PolicySource = &src
		}
	}

	result := make([]imageJSON, 0, len(agg))
	for _, img := range agg {
		result = append(result, *img)
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].ImageRef < result[j].ImageRef
	})

	return result
}

func getOrCreateAggregate(agg map[string]*imageJSON, imageRef string) *imageJSON {
	img, ok := agg[imageRef]
	if ok {
		return img
	}

	img = &imageJSON{
		ImageRef:         imageRef,
		Platforms:        []string{},
		UsedByServices:   []string{},
		UsedByContainers: []string{},
	}

	parsed, parseErr := image.Parse(imageRef)
	if parseErr == nil {
		img.Registry = parsed.Registry
		img.Repository = parsed.Repository

		if parsed.HasTag {
			tag := parsed.Tag
			img.Tag = &tag
		}
	}

	agg[imageRef] = img

	return img
}

func applyCheckData(img *imageJSON, checks []db.ImageCheck) {
	for idx := range checks {
		chk := &checks[idx]
		img.Platforms = append(img.Platforms, chk.Platform)

		if img.RemoteDigest == nil && chk.RemoteDigest.Valid {
			digest := chk.RemoteDigest.String
			img.RemoteDigest = &digest
		}

		if img.IndexDigest == nil && chk.IndexDigest.Valid {
			digest := chk.IndexDigest.String
			img.IndexDigest = &digest
		}

		if img.FailureClass == nil && chk.FailureClass.Valid {
			cls := chk.FailureClass.String
			img.FailureClass = &cls
		}

		if img.FailureDetail == nil && chk.FailureDetail.Valid {
			detail := chk.FailureDetail.String
			img.FailureDetail = &detail
		}

		if img.LastCheckAt == nil {
			lastCheck := time.Unix(chk.LastCheckAt, 0).UTC().Format(time.RFC3339)
			img.LastCheckAt = &lastCheck
		}
	}
}

// Priority levels for imageStatePriority. Higher = more actionable.
const (
	prioAuthFailed      = 5
	prioUpdateAvailable = 4
)

// imageStatePriority returns a numeric priority for a given update state so that
// the most actionable state wins when multiple services share the same image ref.
// Higher number = higher priority.
func imageStatePriority(state string) int {
	switch state {
	case imagecheck.StateAuthFailed:
		return prioAuthFailed
	case imagecheck.StateUpdateAvailable:
		return prioUpdateAvailable
	case imagecheck.StateMajorAvailable:
		return 3
	case imagecheck.StateCurrent:
		return 2
	case imagecheck.StateMonitor:
		return 1
	case imagecheck.StatePinned:
		return 0
	default:
		return -1
	}
}

func ptrOrEmpty(ptr *string) string {
	if ptr == nil {
		return ""
	}

	return *ptr
}

// deriveImageStateForService returns the update state and policy source for a single
// service's contribution to an image aggregate. The caller is responsible for choosing
// the highest-priority result across all services that share the same image ref.
func deriveImageStateForService(img *imageJSON, svc *db.Service) (state, policySource string) {
	parsed, parseErr := image.Parse(img.ImageRef)
	if parseErr == nil && (image.IsDigestPinned(parsed) || image.IsSemverPinned(parsed)) {
		return imagecheck.StatePinned, string(labels.SourceDefault)
	}

	var lblMap map[string]string

	if svc.Labels.Valid {
		jsonErr := json.Unmarshal([]byte(svc.Labels.String), &lblMap)
		if jsonErr != nil {
			lblMap = nil
		}
	}

	pol := labels.Read(lblMap, labels.Defaults{})
	polSrc := string(pol.UpdateSource)

	if pol.Update == labels.UpdateMonitorOnly || pol.Update == labels.UpdateDisabled {
		return imagecheck.StateMonitor, polSrc
	}

	if img.FailureClass != nil {
		return imagecheck.StateAuthFailed, polSrc
	}

	if img.RemoteDigest != nil {
		runningDigest := ptrOrEmpty(img.RunningDigest)

		if runningDigest != "" && runningDigest == *img.RemoteDigest {
			return imagecheck.StateCurrent, polSrc
		}

		return imagecheck.StateUpdateAvailable, polSrc
	}

	return "", polSrc
}

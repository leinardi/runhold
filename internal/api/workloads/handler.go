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

package workloads

import (
	"net/http"
	"sort"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/api/releaseview"
	"github.com/leinardi/runhold/internal/consumers"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/maintenance"
	"github.com/leinardi/runhold/internal/rollout"
	"github.com/leinardi/runhold/internal/sessionsource"
	"github.com/leinardi/runhold/internal/workloadid"
)

// workloadJSON is the API shape. Slices are always emitted, never null: an empty list is a real
// answer ("no nodes yet"), while null reads as "no information".
type workloadJSON struct {
	ID                   string   `json:"id"`
	Type                 string   `json:"type"`
	Name                 string   `json:"name"`
	Project              *string  `json:"project"`
	Status               string   `json:"status"`
	ReplicasDesired      *int64   `json:"replicasDesired"`
	ReplicasRunning      *int64   `json:"replicasRunning"`
	ImageRef             string   `json:"imageRef"`
	ImageDigest          *string  `json:"imageDigest"`
	ImageState           string   `json:"imageState"`
	ImageRefs            []string `json:"imageRefs,omitempty"`
	ImageDigests         []string `json:"imageDigests,omitempty"`
	UpdateState          *string  `json:"updateState"`
	UpdateDecision       *string  `json:"updateDecision"`
	UpdateReason         *string  `json:"updateReason"`
	RolloutState         *string  `json:"rolloutState"`
	RefreshBlockedReason *string  `json:"refreshBlockedReason"`
	RefreshCommand       []string `json:"refreshCommand,omitempty"`
	// Release is what release detection found for this workload's image. Absent when it has not
	// answered for this reference — "no answer" and "nothing newer" are different facts.
	Release *releaseview.ReleaseJSON `json:"release,omitempty"`
	Flags   []string                 `json:"flags"`
	// Group and Description are runhold.group and runhold.description, read off the declaration and
	// never written by Runhold. Absent when the label is not set: a workload with no group is not in
	// a group named "".
	Group       *string  `json:"group,omitempty"`
	Description *string  `json:"description,omitempty"`
	Nodes       []string `json:"nodes"`
	AgentIDs    []string `json:"agentIds"`
	Stale       bool     `json:"stale"`
	Protected   bool     `json:"protected"`
	CreatedAt   *string  `json:"createdAt"`
}

type chipCountsJSON struct {
	All              int `json:"all"`
	NeedsAttention   int `json:"needsAttention"`
	UpdatesAvailable int `json:"updatesAvailable"`
	// ReleasesAvailable counts workloads whose repository publishes a newer release. Separate from
	// UpdatesAvailable because the two chips mean different things: one offers an action, the other
	// reports something only an IaC change can adopt.
	ReleasesAvailable int `json:"releasesAvailable"`
}

type listResponse struct {
	Items []workloadJSON `json:"items"`
	Total int            `json:"total"`
	// Projects is every Compose project in the inventory, not just the ones on this page — a project
	// picker built from the page would lose the option that filters to a project the page does not
	// contain, which is exactly the option an operator is reaching for.
	Projects []string `json:"projects"`
	// Groups is every runhold.group value in the inventory, for the same reason Projects is whole
	// rather than per page: a group filter built from the loaded page cannot offer the group the
	// page does not contain.
	Groups []string       `json:"groups"`
	Counts chipCountsJSON `json:"counts"`
	Facets facetsJSON     `json:"facets"`
}

// facetCountJSON is one value of a filter-bar facet and how many workloads choosing it would leave.
type facetCountJSON struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

// facetsJSON carries the per-value counts behind the type, project and group menus.
type facetsJSON struct {
	Types    []facetCountJSON `json:"types"`
	Projects []facetCountJSON `json:"projects"`
	Groups   []facetCountJSON `json:"groups"`
}

// ImageDefaults supplies the configured label defaults, so a service's update policy is read here
// exactly as the image-check engine read it when it wrote the check row. Satisfied by
// *imagecheck.Engine; nil is valid and yields the zero defaults.
type ImageDefaults interface {
	Defaults() labels.Defaults
}

// Handler serves /api/workloads.
type Handler struct {
	queries  *db.Queries
	defaults ImageDefaults
	// projector supplies the declared Compose project model that orphan classification rests on.
	// Nil is valid and means there is no declaration authority at all, which suppresses the
	// orphaned-compose-container flag entirely — the same answer every unprovable case gives.
	projector *consumers.Projector
	// dispatcher and refresher are the mutating half: the first sends the action and writes its
	// audit event, the second records the attempt in the refresh history the same way every other
	// refresh is recorded. Both nil on a read-only handler, which refuses the action rather than
	// dispatching into nothing.
	dispatcher *dispatcher.Dispatcher
	refresher  *maintenance.Refresher
	// presence reports each agent's live hub session, which is what makes a stored capability
	// report current. Nil means nothing can be shown as refreshable, which is the honest answer for
	// a controller that cannot tell which agents are connected.
	presence sessionsource.CurrentSessionSource
}

// New returns a read-only Handler.
func New(queries *db.Queries, defaults ImageDefaults, projector *consumers.Projector) *Handler {
	return &Handler{queries: queries, defaults: defaults, projector: projector}
}

// WithRefresh wires the Compose digest refresh. A handler without it serves the projection and
// refuses the action, which is what a controller with no dispatcher can honestly offer.
func (hdl *Handler) WithRefresh(
	disp *dispatcher.Dispatcher,
	refresher *maintenance.Refresher,
	presence sessionsource.CurrentSessionSource,
) *Handler {
	hdl.dispatcher = disp
	hdl.refresher = refresher
	hdl.presence = presence

	return hdl
}

// List handles GET /api/workloads.
func (hdl *Handler) List(resp http.ResponseWriter, req *http.Request) {
	all, err := hdl.project(req)
	if err != nil {
		apierr.WriteInternal(resp, "project workloads", err)

		return
	}

	query := req.URL.Query()

	// Search, type and project narrow the set; the chip then filters what remains. The chip counts
	// are computed over that narrowed set rather than the whole inventory, because that is what the
	// filter bar shows them next to — a count that ignored the active search would contradict the
	// list under it.
	flt := filters{
		search:  strings.TrimSpace(query.Get("search")),
		kind:    query.Get("type"),
		project: query.Get("project"),
		group:   query.Get("group"),
	}
	chip := query.Get("chip")

	narrowed := applyFilters(all, flt)

	counts := countChips(narrowed)

	matched := applyChip(narrowed, chip)

	sortWorkloads(matched, query.Get("sort"), query.Get("dir"))

	limit, offset := apierr.ParsePagination(req)
	page := apierr.Paginate(matched, offset, limit)

	items := make([]workloadJSON, 0, len(page))
	for idx := range page {
		items = append(items, toJSON(&page[idx]))
	}

	apierr.WriteJSON(resp, "encode workloads", listResponse{
		Items:    items,
		Total:    len(matched),
		Projects: projectNames(all),
		Groups:   groupNames(all),
		Counts:   counts,
		Facets:   countFacets(all, flt, chip),
	})
}

// Get handles GET /api/workloads/{id}.
func (hdl *Handler) Get(resp http.ResponseWriter, req *http.Request) {
	workloadID := chi.URLParam(req, "id")

	all, err := hdl.project(req)
	if err != nil {
		apierr.WriteInternal(resp, "project workloads", err)

		return
	}

	// Matched on decoded identity, not on the raw string: two encoders produce these ids (the
	// server and the browser), and a lookup by byte equality would fail on any difference between
	// them however semantically identical the identity is.
	wanted, parseErr := workloadid.Parse(workloadID)
	if parseErr != nil {
		apierr.WriteNotFound(resp)

		return
	}

	for idx := range all {
		if !sameWorkload(all[idx].ID, &wanted) {
			continue
		}

		apierr.WriteJSON(resp, "encode workload", toJSON(&all[idx]))

		return
	}

	apierr.WriteNotFound(resp)
}

func (hdl *Handler) imageDefaults() labels.Defaults {
	if hdl.defaults == nil {
		return labels.Defaults{}
	}

	return hdl.defaults.Defaults()
}

// sameWorkload reports whether an id from the projection denotes the identity the caller asked for.
func sameWorkload(candidate string, wanted *workloadid.ID) bool {
	parsed, err := workloadid.Parse(candidate)
	if err != nil {
		return false
	}

	return parsed == *wanted
}

func (hdl *Handler) project(req *http.Request) ([]workload, error) {
	snap, err := readSnapshot(req.Context(), hdl.queries)
	if err != nil {
		return nil, err
	}

	lkp := hdl.lookups(snap)

	return derive(snap, lkp), nil
}

// lookups assembles the projection's side tables from one snapshot.
//
// Shared by every path that derives workloads, so the refresh gate reads the same projection the
// list endpoint serves rather than a slightly different one.
func (hdl *Handler) lookups(snap *snapshot) *lookups {
	lkp := buildLookups(snap, hdl.imageDefaults(), hdl.presence)

	// Built from rows the snapshot already read, so the orphan flag describes the same moment as
	// every other field. The freshness and session rules stay the projector's — this only decides
	// where the rows come from.
	if hdl.projector != nil {
		lkp.composeAuthority = hdl.projector.BuildComposeAuthority(&snap.composeRows)
	}

	return lkp
}

// projectNames lists the distinct Compose projects present, sorted so the picker does not reorder
// itself between polls.
func projectNames(all []workload) []string {
	names := make([]string, 0, len(all))
	for idx := range all {
		names = append(names, all[idx].Project)
	}

	return uniqueSorted(names)
}

// groupNames is every runhold.group value present, over the whole inventory rather than the page.
func groupNames(all []workload) []string {
	names := make([]string, 0, len(all))
	for idx := range all {
		names = append(names, all[idx].Group)
	}

	return uniqueSorted(names)
}

// countFacets counts each facet's values with every OTHER active filter applied but not its own, so
// a count is what the list would show if that value were chosen — the same rule the console's
// filter bar follows. A count that honored its own facet would show every other value as zero.
func countFacets(all []workload, flt filters, chip string) facetsJSON {
	without := func(unset func(*filters)) []workload {
		scoped := flt
		unset(&scoped)

		return applyChip(applyFilters(all, scoped), chip)
	}

	return facetsJSON{
		Types: facetCounts(
			without(func(scoped *filters) { scoped.kind = "" }),
			func(wkl *workload) string { return wkl.Type },
		),
		Projects: facetCounts(
			without(func(scoped *filters) { scoped.project = "" }),
			func(wkl *workload) string { return wkl.Project },
		),
		Groups: facetCounts(
			without(func(scoped *filters) { scoped.group = "" }),
			func(wkl *workload) string { return wkl.Group },
		),
	}
}

// facetCounts tallies one facet over rows, sorted by value. Rows without a value are skipped: "no
// group" is not a group, and a menu entry for it would filter on something the API cannot express.
func facetCounts(rows []workload, get func(*workload) string) []facetCountJSON {
	counts := make(map[string]int)

	for idx := range rows {
		value := get(&rows[idx])
		if value == "" {
			continue
		}

		counts[value]++
	}

	result := make([]facetCountJSON, 0, len(counts))
	for value, count := range counts {
		result = append(result, facetCountJSON{Value: value, Count: count})
	}

	sort.Slice(result, func(i, j int) bool { return result[i].Value < result[j].Value })

	return result
}

// filters are the narrowing query parameters, all optional.
type filters struct {
	search  string
	kind    string
	project string
	group   string
}

func applyFilters(all []workload, flt filters) []workload {
	result := make([]workload, 0, len(all))

	for idx := range all {
		wkl := &all[idx]

		if flt.kind != "" && wkl.Type != flt.kind {
			continue
		}

		if flt.project != "" && wkl.Project != flt.project {
			continue
		}

		if flt.group != "" && wkl.Group != flt.group {
			continue
		}

		if !matchesSearch(wkl, flt.search) {
			continue
		}

		result = append(result, *wkl)
	}

	return result
}

// matchesSearch matches name, image reference and node name — the three things an operator has in
// front of them when they go looking for a workload.
func matchesSearch(wkl *workload, search string) bool {
	if search == "" {
		return true
	}

	needle := strings.ToLower(search)

	// Name, image and node, exactly as ui/workloads.md defines the search box. Not the project:
	// that is its own filter parameter, and folding it in here would make a project name match
	// workloads the operator did not search for.
	haystacks := append([]string{wkl.Name, wkl.ImageRef}, wkl.Nodes...)
	haystacks = append(haystacks, wkl.ImageRefs...)

	for _, value := range haystacks {
		if strings.Contains(strings.ToLower(value), needle) {
			return true
		}
	}

	return false
}

// Chip filters, matching the filter bar in ui/workloads.md.
const (
	chipAll              = "all"
	chipNeedsAttention   = "needsAttention"
	chipUpdatesAvailable = "updatesAvailable"
	chipNewRelease       = "newRelease"
)

// needsAttention is the spec's exact formula: failed, or rolling back right now. Deliberately not
// "anything not running" — a paused or scaled-to-zero workload with no rollback is not a problem,
// and sweeping it in would make the chip a count nobody can act on.
//
// The rollback test is the live state, not the rollback-detected badge: that badge is also raised
// for "rollback_completed", and counting a finished rollback would park a recovered service in the
// chip until Docker overwrote the field.
func needsAttention(wkl *workload) bool {
	if wkl.Status == statusFailed {
		return true
	}

	return rollout.IsActive(wkl.RolloutState)
}

func updatesAvailable(wkl *workload) bool {
	return wkl.UpdateState == checkmodel.StateUpdateAvailable
}

// releaseAvailable counts a workload the projection has an actual newer release for.
//
// It reads the projected release object rather than the update state, because a minor or patch
// release never changes the update state at all — counting only major-available would undercount
// the chip against the rows it filters to.
func releaseAvailable(wkl *workload) bool {
	if wkl.Release == nil {
		return false
	}

	switch wkl.Release.Status {
	case checkmodel.ReleaseStatusMajorAvailable,
		checkmodel.ReleaseStatusMinorAvailable,
		checkmodel.ReleaseStatusPatchAvailable:
		return true
	default:
		return false
	}
}

func countChips(all []workload) chipCountsJSON {
	counts := chipCountsJSON{All: len(all)}

	for idx := range all {
		if needsAttention(&all[idx]) {
			counts.NeedsAttention++
		}

		if updatesAvailable(&all[idx]) {
			counts.UpdatesAvailable++
		}

		if releaseAvailable(&all[idx]) {
			counts.ReleasesAvailable++
		}
	}

	return counts
}

func applyChip(all []workload, chip string) []workload {
	if chip == "" || chip == chipAll {
		return all
	}

	result := make([]workload, 0, len(all))

	for idx := range all {
		wkl := &all[idx]

		switch chip {
		case chipNeedsAttention:
			if needsAttention(wkl) {
				result = append(result, *wkl)
			}
		case chipUpdatesAvailable:
			if updatesAvailable(wkl) {
				result = append(result, *wkl)
			}
		case chipNewRelease:
			if releaseAvailable(wkl) {
				result = append(result, *wkl)
			}
		default:
			// An unrecognized chip filters nothing rather than everything: the alternative is an
			// empty page that looks like "you have no workloads".
			result = append(result, *wkl)
		}
	}

	return result
}

// sortWorkloads orders the result. Name is the default and the tie-break for every other key, so
// the order is total — an unstable list reshuffles under the operator between polls.
func sortWorkloads(all []workload, key, dir string) {
	less := func(i, j int) bool { return all[i].Name < all[j].Name }

	switch key {
	case "status":
		less = func(i, j int) bool {
			if all[i].Status != all[j].Status {
				return all[i].Status < all[j].Status
			}

			return all[i].Name < all[j].Name
		}
	case "type":
		less = func(i, j int) bool {
			if all[i].Type != all[j].Type {
				return all[i].Type < all[j].Type
			}

			return all[i].Name < all[j].Name
		}
	case "updated":
		less = func(i, j int) bool {
			if all[i].CreatedAt != all[j].CreatedAt {
				return all[i].CreatedAt < all[j].CreatedAt
			}

			return all[i].Name < all[j].Name
		}
	}

	if dir == "desc" {
		inner := less
		less = func(i, j int) bool { return inner(j, i) }
	}

	sort.SliceStable(all, less)
}

func toJSON(wkl *workload) workloadJSON {
	rec := workloadJSON{
		ID:              wkl.ID,
		Type:            wkl.Type,
		Name:            wkl.Name,
		Status:          wkl.Status,
		ReplicasDesired: wkl.ReplicasDesired,
		ReplicasRunning: wkl.ReplicasRunning,
		ImageRef:        wkl.ImageRef,
		ImageState:      wkl.ImageState,
		ImageRefs:       wkl.ImageRefs,
		ImageDigests:    wkl.ImageDigests,
		Flags:           orEmpty(wkl.Flags),
		Nodes:           orEmpty(wkl.Nodes),
		AgentIDs:        orEmpty(wkl.AgentIDs),
		Stale:           wkl.Stale,
		Protected:       wkl.Protected,
	}

	if wkl.Project != "" {
		rec.Project = &wkl.Project
	}

	if wkl.Group != "" {
		rec.Group = &wkl.Group
	}

	if wkl.Description != "" {
		rec.Description = &wkl.Description
	}

	if wkl.ImageDigest != "" {
		rec.ImageDigest = &wkl.ImageDigest
	}

	// Absent rather than defaulted: for a Compose or standalone workload there is no image check
	// yet (Phase 6 adds them), and reporting "current" would claim an answer nobody computed.
	if wkl.UpdateState != "" {
		rec.UpdateState = &wkl.UpdateState
	}

	// Only a Swarm service has one at all, and only while Docker is reporting a rollout: an empty
	// string would read as a rollout state named "", which is not a state Docker has.
	if wkl.RolloutState != "" {
		rec.RolloutState = &wkl.RolloutState
	}

	if wkl.UpdateDecision != "" {
		rec.UpdateDecision = &wkl.UpdateDecision
	}

	if wkl.UpdateReason != "" {
		rec.UpdateReason = &wkl.UpdateReason
	}

	if wkl.RefreshBlockedReason != "" {
		rec.RefreshBlockedReason = &wkl.RefreshBlockedReason
	}

	rec.RefreshCommand = wkl.RefreshCommand
	rec.Release = wkl.Release

	if wkl.CreatedAt != "" {
		rec.CreatedAt = &wkl.CreatedAt
	}

	return rec
}

func orEmpty(values []string) []string {
	if values == nil {
		return []string{}
	}

	return values
}

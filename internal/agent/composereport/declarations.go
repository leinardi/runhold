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

package composereport

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/leinardi/runhold/internal/composedecl"
	"github.com/leinardi/runhold/internal/composeprobe"
	"github.com/leinardi/runhold/internal/composescan"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// Declared subcommands. Only these three, and only the name-list forms: full `config` renders the
// project, which resolves every environment value and every file-backed secret it references, and
// none of that is Runhold's to read. The name lists were measured against the pinned plugin build
// and emit bare names with no environment rendered — that measurement is what makes this safe, and
// it fails loudly if a plugin bump changes it.
const (
	subcommandServices = "--services"
	subcommandNetworks = "--networks"
	subcommandVolumes  = "--volumes"
)

var declarationSubcommands = []string{subcommandServices, subcommandNetworks, subcommandVolumes}

// declarationsCeiling is how long a project's declared sets are reused even while every input's
// stamp holds, for the same reason cliVersionCeiling exists: a stamp is metadata.
const declarationsCeiling = time.Hour

// pathStamp is one input file's stamp.
type pathStamp struct {
	path  string
	stamp fileStamp
}

// declEntry is one project's last successful enumeration and the inputs it was taken from.
type declEntry struct {
	plugin   string
	inputs   []pathStamp
	declared wire.ComposeProjectDeclarations
	storedAt time.Time
}

// placedProject is a project put in the snapshot, with the input stamps it was enumerated against.
// inputs is nil when they could not be stamped, and such a project cannot be re-validated.
type placedProject struct {
	key    string
	name   string
	inputs []pathStamp
}

// Declarations enumerates what every configured project declares, as one whole set.
//
// One envelope for all projects, never one message per project, because only a whole set can
// express disappearance: a project removed from the configuration simply stops being enumerated,
// and there is no per-project message that could ever retract what it last said.
//
// Each project's three name lists are reused while its inputs are unchanged, and re-enumerated when
// a config file, an env file, the implicit .env or the resolved plugin changes, and at least hourly
// -- see declaredSets. After the set is assembled, CollectedAt is taken, and only then is every
// project's input re-stamped: one whose inputs moved is dropped and the snapshot marked incomplete.
// Every project that remains was therefore observed unchanged at or after CollectedAt, which is the
// collector's own rule of timestamp before observation.
//
// generation is supplied by the caller, which owns the session it counts within. Nothing here
// invents identity: no agent ID, no session — the hub takes both from the authenticated connection.
func (b *Builder) Declarations(
	ctx context.Context,
	generation int64,
) *wire.ComposeProjectsSnapshot {
	snapshot := &wire.ComposeProjectsSnapshot{
		Version:    wire.ComposeProjectsSnapshotVersion,
		Generation: generation,
		Complete:   true,
	}

	// An agent with no Compose projects has a complete answer without asking anything: it declares
	// nothing. Checked before the CLI, because the default agent image ships no Compose plugin and
	// reporting *that* as incomplete coverage would turn every network and volume on every
	// Swarm-only node unknown, over a question nobody asked.
	if len(b.options.Projects) == 0 {
		snapshot.CollectedAt = b.options.Now().UTC()

		return snapshot
	}

	plugin, err := composeprobe.RequirePlugin(b.pluginPath())
	if err != nil {
		// No usable Compose binary is a complete answer about the agent, but not about its
		// projects: what they declare is unknown, not empty, and an empty set read as authoritative
		// would report every resource they use as unused.
		snapshot.CollectedAt = b.options.Now().UTC()

		markIncomplete(
			snapshot,
			"the Compose CLI could not be resolved, so no project could be enumerated",
		)

		return snapshot
	}

	incomplete, unenumerated, placed := b.enumerateProjects(ctx, plugin, snapshot)

	// Taken here, after every enumeration and before the re-validation, not at the top: a project
	// kept below was seen unchanged by a stamp taken after this instant.
	snapshot.CollectedAt = b.options.Now().UTC()

	unenumerated = append(unenumerated, b.dropChanged(snapshot, plugin, placed)...)

	if len(unenumerated) > 0 {
		incomplete = append(incomplete, "these projects could not be enumerated: "+
			strings.Join(boundedNames(unenumerated), ", "))
	}

	for _, reason := range incomplete {
		markIncomplete(snapshot, reason)
	}

	enforceWireBudget(snapshot)

	return snapshot
}

// enumerateProjects fills snapshot.Projects, returning why the set is incomplete, which projects
// could not be enumerated, and the input stamps each placed project was enumerated against.
func (b *Builder) enumerateProjects(
	ctx context.Context,
	plugin string,
	snapshot *wire.ComposeProjectsSnapshot,
) (incomplete, unenumerated []string, placed []placedProject) {
	for _, key := range sortedKeys(b.options.Projects) {
		if len(snapshot.Projects) >= composedecl.MaxProjects {
			incomplete = append(incomplete, fmt.Sprintf(
				"more than %d Compose projects are configured; the rest were not enumerated",
				composedecl.MaxProjects))

			break
		}

		project := b.options.Projects[key]

		declared, inputs, declErr := b.declaredSets(ctx, key, plugin, &project)
		if declErr != nil {
			// Named, not counted: a project that consistently fails to enumerate is missing from
			// every snapshot, and an operator who is never told which one has nothing to act on.
			unenumerated = append(unenumerated, project.ProjectName)

			continue
		}

		snapshot.Projects = append(snapshot.Projects, *declared)
		placed = append(placed, placedProject{key: key, name: project.ProjectName, inputs: inputs})
	}

	return incomplete, unenumerated, placed
}

// declaredSets is one project's declared sets, reused or enumerated, and the input stamps they
// were taken against (nil when the inputs could not be stamped).
//
// The scan is the gate and it runs every cycle, never cached: it refuses include, extends,
// interpolated, absolute and home-relative paths -- which is what makes the input list complete --
// and it refuses a dependency that is missing or escapes working_dir, so a deleted file ends reuse
// at once. A project it refuses is enumerated as it always was and never cached.
func (b *Builder) declaredSets(
	ctx context.Context,
	key, plugin string,
	project *config.ComposeProjectConfig,
) (*wire.ComposeProjectDeclarations, []pathStamp, error) {
	_, scanErr := composescan.Scan(ctx, composescan.Project{
		WorkingDir:  project.WorkingDir,
		ConfigFiles: project.ConfigFiles,
		EnvFiles:    project.EnvFiles,
	}, b.options.Limits)

	before, beforeAt, stamped := b.declarationInputs(project, plugin)

	if scanErr == nil && stamped {
		cached, hit := b.cachedDeclarations(key, plugin, before)
		if hit {
			return cached, before, nil
		}
	}

	declared, err := b.declare(ctx, plugin, project)
	if err != nil {
		b.forgetDeclarations(key)

		return nil, nil, err
	}

	after, afterAt, afterStamped := b.declarationInputs(project, plugin)

	if scanErr == nil && stamped && afterStamped && sameInputs(before, after) &&
		!racyInputs(before, beforeAt) && !racyInputs(after, afterAt) {
		b.storeDeclarations(key, &declEntry{
			plugin:   plugin,
			inputs:   after,
			declared: *declared,
			storedAt: afterAt,
		})
	} else {
		b.forgetDeclarations(key)
	}

	if !stamped {
		return declared, nil, nil
	}

	return declared, before, nil
}

// declarationInputs stamps every file the three name lists depend on, as projectArgs names them: the
// resolved plugin, the configured config files and env files, and <working_dir>/.env when no env
// file is configured -- Compose loads it only then, and its absence is a valid stamp, so its
// appearance is a change. The child environment is the constant probe environment, and with explicit
// --file flags Compose does not load compose.override.yaml, so nothing else can change the answer.
func (b *Builder) declarationInputs(
	project *config.ComposeProjectConfig,
	plugin string,
) ([]pathStamp, time.Time, bool) {
	paths := []string{plugin}

	for _, file := range project.ConfigFiles {
		paths = append(paths, filepath.Join(project.WorkingDir, file))
	}

	for _, envFile := range project.EnvFiles {
		paths = append(paths, filepath.Join(project.WorkingDir, envFile))
	}

	if len(project.EnvFiles) == 0 {
		paths = append(paths, filepath.Join(project.WorkingDir, ".env"))
	}

	takenAt := b.options.Now()
	inputs := make([]pathStamp, 0, len(paths))

	for _, path := range paths {
		stamp, ok := stampOf(path)
		if !ok {
			return nil, takenAt, false
		}

		inputs = append(inputs, pathStamp{path: path, stamp: stamp})
	}

	return inputs, takenAt, true
}

func sameInputs(left, right []pathStamp) bool {
	if len(left) != len(right) {
		return false
	}

	for idx := range left {
		if left[idx].path != right[idx].path || !left[idx].stamp.same(&right[idx].stamp) {
			return false
		}
	}

	return true
}

func racyInputs(inputs []pathStamp, takenAt time.Time) bool {
	for idx := range inputs {
		if racy(&inputs[idx].stamp, takenAt) {
			return true
		}
	}

	return false
}

func (b *Builder) cachedDeclarations(
	key, plugin string,
	inputs []pathStamp,
) (*wire.ComposeProjectDeclarations, bool) {
	b.declMu.Lock()
	defer b.declMu.Unlock()

	entry := b.decl[key]
	if entry == nil || entry.plugin != plugin || !sameInputs(entry.inputs, inputs) {
		return nil, false
	}

	if b.options.Now().Sub(entry.storedAt) >= declarationsCeiling {
		return nil, false
	}

	declared := wire.ComposeProjectDeclarations{
		Project:     entry.declared.Project,
		Services:    slices.Clone(entry.declared.Services),
		NetworkKeys: slices.Clone(entry.declared.NetworkKeys),
		VolumeKeys:  slices.Clone(entry.declared.VolumeKeys),
	}

	return &declared, true
}

func (b *Builder) storeDeclarations(key string, entry *declEntry) {
	b.declMu.Lock()
	defer b.declMu.Unlock()

	if b.decl == nil {
		b.decl = map[string]*declEntry{}
	}

	b.decl[key] = entry
}

func (b *Builder) forgetDeclarations(key string) {
	b.declMu.Lock()
	defer b.declMu.Unlock()

	delete(b.decl, key)
}

// dropChanged re-stamps every placed project, cached or fresh, and drops from the snapshot any whose
// inputs moved since it was enumerated, forgetting its cache entry. It returns the dropped names, so
// the snapshot is incomplete and the retry re-enumerates them. A project whose inputs could not be
// stamped is kept, as every project was before there were stamps to compare.
func (b *Builder) dropChanged(
	snapshot *wire.ComposeProjectsSnapshot,
	plugin string,
	placed []placedProject,
) []string {
	var dropped []string

	kept := snapshot.Projects[:0]

	for idx := range placed {
		project := b.options.Projects[placed[idx].key]

		if placed[idx].inputs != nil {
			now, _, ok := b.declarationInputs(&project, plugin)
			if !ok || !sameInputs(placed[idx].inputs, now) {
				b.forgetDeclarations(placed[idx].key)

				dropped = append(dropped, placed[idx].name)

				continue
			}
		}

		kept = append(kept, snapshot.Projects[idx])
	}

	snapshot.Projects = kept

	return dropped
}

// enforceWireBudget refuses to send a set that does not fit the wire.
//
// Not a cosmetic bound: both ends of the websocket set a read limit at wire.MaxMessageBytes, so an
// oversized envelope does not arrive truncated — it drops the connection, and a snapshot that is
// always oversized turns into a permanent reconnect loop. An envelope that will not fit is emptied
// and marked incomplete, which reads as "coverage unknown" and changes nothing about what is
// already stored.
func enforceWireBudget(snapshot *wire.ComposeProjectsSnapshot) {
	fits, size := composedecl.FitsWire(snapshot)
	if fits {
		return
	}

	snapshot.Projects = nil

	markIncomplete(snapshot, fmt.Sprintf(
		"the declared project set encodes to %d bytes, over the %d-byte limit for one snapshot",
		size, composedecl.MaxEncodedBytes))
}

// declare enumerates one project's services, networks and volumes.
//
// Every failure is a refusal to report this project rather than a guess about it: an empty list is
// a real answer ("this project declares no volumes") and must never stand in for "the CLI did not
// answer", which is what would turn a lost invocation into a volume reported as unused.
func (b *Builder) declare(
	ctx context.Context,
	plugin string,
	project *config.ComposeProjectConfig,
) (*wire.ComposeProjectDeclarations, error) {
	declared := &wire.ComposeProjectDeclarations{Project: project.ProjectName}

	for _, subcommand := range declarationSubcommands {
		names, err := b.names(ctx, plugin, project, subcommand)
		if err != nil {
			return nil, err
		}

		switch subcommand {
		case subcommandServices:
			declared.Services = names
		case subcommandNetworks:
			declared.NetworkKeys = names
		case subcommandVolumes:
			declared.VolumeKeys = names
		}
	}

	return declared, nil
}

// names runs one name-list subcommand and returns what it listed.
func (b *Builder) names(
	ctx context.Context,
	plugin string,
	project *config.ComposeProjectConfig,
	subcommand string,
) ([]string, error) {
	out, err := b.options.Run(ctx, plugin, projectArgs(project, subcommand)...)
	if err != nil {
		return nil, fmt.Errorf("compose config %s for %q: %w", subcommand, project.ProjectName, err)
	}

	limit := limitFor(subcommand)

	var (
		names []string
		seen  = map[string]bool{}
	)

	for line := range strings.SplitSeq(string(out), "\n") {
		name := strings.TrimSpace(line)
		if name == "" || seen[name] {
			continue
		}

		if len(name) > composedecl.MaxNameBytes {
			return nil, fmt.Errorf( //nolint:err113 // names one project's own oversized entry
				"compose config %s for %q listed a name of %d bytes",
				subcommand, project.ProjectName, len(name))
		}

		if len(names) >= limit {
			return nil, fmt.Errorf( //nolint:err113 // names the project and the bound it exceeded
				"compose config %s for %q listed more than %d entries",
				subcommand, project.ProjectName, limit)
		}

		seen[name] = true

		names = append(names, name)
	}

	return names, nil
}

// limitFor is how many entries one subcommand may list before the project is refused rather than
// reported short: a truncated list would read as a project declaring fewer resources than it does,
// which is the direction that ends with something being called safe to remove.
func limitFor(subcommand string) int {
	switch subcommand {
	case subcommandServices:
		return composedecl.MaxServices
	case subcommandVolumes:
		return composedecl.MaxVolumeKeys
	default:
		return composedecl.MaxNetworkKeys
	}
}

// allProfiles enables every profile the project defines, whether or not the agent's configuration
// lists it.
//
// The configured profiles are deliberately *not* what this enumeration uses. A service behind a
// profile is absent from the project without it, and an operator who ran `docker compose --profile
// gpu up` against a project whose agent entry names no profiles would leave that service running
// and undeclared. Two readers treat a declaration set as authoritative, and both would then be
// confidently wrong: the resource projection would call the profiled service's network and volume
// unused, and orphan classification would report its live containers as leftovers safe to delete.
//
// Enumerating every profile can only over-report — a declared service that is not running is not a
// claim that it is — and over-reporting is the direction this whole model is allowed to be wrong in.
// The configured profiles still decide the refresh argv, where they mean something else entirely:
// which services `up` may touch.
const allProfiles = "*"

// projectArgs is the argv prefix every enumeration shares: the project's own identity and files,
// from structured configuration and never from free text.
//
// Every file path is made absolute. The configuration stores them relative to `working_dir`, but
// Compose resolves `--file` and `--env-file` against the *process* working directory —
// `--project-directory` only rebases the relative paths inside the model — and the agent's own
// working directory is not the project's (it is `/` in the documented container deployment). A
// relative `--file compose.yaml` therefore reads `/compose.yaml`, and every project would report as
// unenumerable.
func projectArgs(project *config.ComposeProjectConfig, subcommand string) []string {
	args := []string{
		"--project-name", project.ProjectName,
		"--project-directory", project.WorkingDir,
	}

	for _, file := range project.ConfigFiles {
		args = append(args, "--file", filepath.Join(project.WorkingDir, file))
	}

	for _, envFile := range project.EnvFiles {
		args = append(args, "--env-file", filepath.Join(project.WorkingDir, envFile))
	}

	args = append(args, "--profile", allProfiles)

	return append(args, "config", subcommand)
}

// markIncomplete records that this snapshot is not the whole truth, keeping the first reason and
// noting that others followed.
func markIncomplete(snapshot *wire.ComposeProjectsSnapshot, reason string) {
	snapshot.Complete = false

	switch {
	case snapshot.IncompleteReason == "":
		snapshot.IncompleteReason = reason
	case strings.HasSuffix(snapshot.IncompleteReason, " (and more)"):
	default:
		snapshot.IncompleteReason += " (and more)"
	}
}

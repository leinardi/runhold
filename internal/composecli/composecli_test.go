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

package composecli_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leinardi/runhold/internal/composeauth"
	"github.com/leinardi/runhold/internal/composecli"
	"github.com/leinardi/runhold/internal/composelabels"
	"github.com/leinardi/runhold/internal/composeprobe"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// theHash is what the CLI reports and what the containers carry, in the shape Compose actually
// emits: a bare sha256 in hex.
const theHash = "bc2a642545e35d2067017bb7cfa5bab943c06eea98c44be0ff7e73f4357537b2"

// otherHash is a different declaration, used for the drift case.
const otherHash = "0000000000000000000000000000000000000000000000000000000000000000"

// errCLIFailed stands in for whatever a failed invocation returns; only the fact of the failure
// matters to the checks under test.
var errCLIFailed = errors.New("compose invocation failed")

const composeFile = `services:
  web:
    image: nginx:1
`

// TestPreflightPasses establishes the baseline every refusal case below is a single mutation away
// from: a configured project, one running instance whose labels, image and platform are the ones
// the controller decided against, a declaration that still matches, and the project's declared
// network already there.
func TestPreflightPasses(t *testing.T) {
	t.Parallel()

	world := newWorld(t)

	result, err := world.preflight()
	if err != nil {
		t.Fatalf("preflight: %v", err)
	}

	if len(result.ContainerIDs) != 1 || result.ContainerIDs[0] != "container-1" {
		t.Errorf("instances = %v, want the one backing container", result.ContainerIDs)
	}

	// The frozen count is the whole reason it is captured here: Compose's own ServiceHash excludes
	// scale, so parity says nothing about it and `up` must be told what it was.
	if result.Scale != 1 {
		t.Errorf("scale = %d, want 1", result.Scale)
	}

	if result.ConfigHash != theHash {
		t.Errorf("config hash = %q, want the one both sides reported", result.ConfigHash)
	}

	if result.ImageRef != "nginx:1" {
		t.Errorf("image = %q, want what the instance runs", result.ImageRef)
	}

	if strings.Join(result.DeclaredNetworks, ",") != "default" {
		t.Errorf("declared networks = %v, want the project's own", result.DeclaredNetworks)
	}
}

// TestPreflightRefusals walks every numbered check. Each case changes exactly one thing about the
// passing world, so the reason it names is the reason that check produced and not a side effect of
// an unrelated difference.
//

func TestPreflightRefusals(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		apply func(w *world)
		want  composecli.Reason
	}{
		{
			// The configured entry is the authoritative gate. A project Runhold was never told about is
			// not a project it may act on, whatever the containers' labels say.
			name:  "project not configured on this node",
			apply: func(w *world) { w.target.Project = "shop" },
			want:  composecli.ReasonProjectNotConfigured,
		},
		{
			name:  "the operation names no service",
			apply: func(w *world) { w.target.Service = "" },
			want:  composecli.ReasonNoTargetService,
		},
		{
			name:  "no container carries the service's labels",
			apply: func(w *world) { w.facts.Containers[0].Labels[composelabels.Service] = "db" },
			want:  composecli.ReasonNoInstances,
		},
		{
			// A Swarm task container belongs to a service Docker reconciles; a Compose refresh has no
			// business touching one, and it is excluded from membership rather than refused later.
			name:  "swarm task container is not an instance",
			apply: func(w *world) { w.facts.Containers[0].SwarmTaskID = "task-1" },
			want:  composecli.ReasonNoInstances,
		},
		{
			name:  "one-off `compose run` container",
			apply: func(w *world) { w.facts.Containers[0].Labels[composelabels.OneOff] = "True" },
			want:  composecli.ReasonOneOff,
		},
		{
			// `up` would start a stopped instance rather than refresh it, which is a deployment.
			name:  "an instance is stopped",
			apply: func(w *world) { w.facts.Containers[0].Status = "exited" },
			want:  composecli.ReasonNotAllRunning,
		},
		{
			name: "two instances share a container number",
			apply: func(w *world) {
				w.addInstance("container-2", "nginx:1", theHash, "1")
			},
			want: composecli.ReasonAmbiguousInstances,
		},
		{
			name: "an instance has no container number",
			apply: func(w *world) {
				delete(w.facts.Containers[0].Labels, composelabels.ContainerNumber)
			},
			want: composecli.ReasonAmbiguousInstances,
		},
		{
			// The empty value is a refusal, not "not seen yet": tracking presence with the value
			// itself would let the first instance's silence be filled in by the second's answer,
			// and the verdict would then depend on which container the daemon listed first.
			name: "one instance's platform is unknown, the other's is not",
			apply: func(w *world) {
				w.facts.Containers[0].PlatformOS = ""
				w.addInstance("container-2", "nginx:1", theHash, "2")
			},
			want: composecli.ReasonBindingMismatch,
		},
		{
			name: "one instance carries no config hash",
			apply: func(w *world) {
				delete(w.facts.Containers[0].Labels, composelabels.ConfigHash)
				w.addInstance("container-2", "nginx:1", theHash, "2")
			},
			want: composecli.ReasonConfigHashDrift,
		},
		{
			name: "the instances run different images",
			apply: func(w *world) {
				w.addInstance("container-2", "nginx:2", theHash, "2")
			},
			want: composecli.ReasonMixedImages,
		},
		{
			name: "the instances were created from different declarations",
			apply: func(w *world) {
				w.addInstance("container-2", "nginx:1", otherHash, "2")
			},
			want: composecli.ReasonConfigHashDrift,
		},
		{
			// Check 5: same repository and tag. Only the digest may differ, and it is not compared.
			name:  "the running tag is not the one Runhold checked",
			apply: func(w *world) { w.binding.ImageRef = "nginx:2" },
			want:  composecli.ReasonImageMismatch,
		},
		{
			name:  "the running platform is not the one Runhold checked",
			apply: func(w *world) { w.binding.PlatformArch = "arm64" },
			want:  composecli.ReasonBindingMismatch,
		},
		{
			// Unknown is a mismatch, not a pass: a node can run containers of another platform under
			// emulation, so silence is not evidence that the platform agrees.
			name:  "Docker reports no platform for the instances",
			apply: func(w *world) { w.facts.Containers[0].PlatformOS = "" },
			want:  composecli.ReasonBindingMismatch,
		},
		{
			name:  "the credential decision was made against another registry",
			apply: func(w *world) { w.binding.RegistryHost = "ghcr.io" },
			want:  composecli.ReasonBindingMismatch,
		},
		{
			name:  "the binding names no platform",
			apply: func(w *world) { w.binding.PlatformOS = "" },
			want:  composecli.ReasonBindingMismatch,
		},
		{
			// No Docker config on this node and no anonymous resolution: nothing can pull.
			name:  "no credential for the bound registry",
			apply: func(w *world) { w.binding.AnonymouslyResolved = false },
			want:  composecli.ReasonNoCredential,
		},
		{
			// "No plugin anywhere" is not reachable from here: composeprobe falls back to the standard
			// plugin directories and PATH for a native agent, so on any machine with Docker installed
			// the pinned path being empty still resolves. That resolution has its own test inside
			// composeprobe, where the search directories can be emptied; what this covers is the other
			// half — a plugin that resolves but cannot be run.
			name:  "the plugin cannot be invoked",
			apply: func(w *world) { w.runErrs["version --short"] = errCLIFailed },
			want:  composecli.ReasonCLIUnavailable,
		},
		{
			name:  "the plugin does not report a version",
			apply: func(w *world) { w.runs["version --short"] = "not a version" },
			want:  composecli.ReasonCLIUnavailable,
		},
		{
			// A containerized agent that cannot identify its own container cannot show that the file it
			// reads is the file the daemon reads.
			name: "path identity cannot be proven",
			apply: func(w *world) {
				w.opts.Environment = composeprobe.Environment{Containerized: true}
			},
			want: composecli.ReasonPathIdentityUnproven,
		},
		{
			// An agent that could not read its own /proc/self is not known to be native, so the
			// proof refuses rather than skipping itself.
			name: "the environment could not be established",
			apply: func(w *world) {
				w.opts.Environment = composeprobe.Environment{
					Undetermined: "cannot read /proc/self/mountinfo",
				}
			},
			want: composecli.ReasonPathIdentityUnproven,
		},
		{
			// Compose resolves every relative path against the working directory, so it is checked
			// alongside the files rather than assumed from them. In practice the scan refuses first
			// — it cannot read a file under a directory that is not there — and the explicit
			// working-directory resolution behind it is the fail-closed guard for the case where
			// the two disagree.
			name: "the working directory is gone",
			apply: func(w *world) {
				w.opts.Project.WorkingDir = filepath.Join(w.dir, "moved-away")
			},
			want: composecli.ReasonProjectUnsupported,
		},
		{
			name: "the project's files are a shape this refresh cannot account for",
			apply: func(w *world) {
				w.writeCompose("services:\n  web:\n    image: nginx:1\n    build: .\n")
			},
			want: composecli.ReasonProjectUnsupported,
		},
		{
			name: "the project no longer declares the service",
			apply: func(w *world) {
				w.runs["config --services"] = "db\n"
			},
			want: composecli.ReasonServiceNotDeclared,
		},
		{
			name: "the declaration changed since the instances were created",
			apply: func(w *world) {
				w.runs["config --hash web"] = "web " + otherHash
			},
			want: composecli.ReasonConfigHashDrift,
		},
		{
			name: "the CLI reports something that is not a hash",
			apply: func(w *world) {
				w.runs["config --hash web"] = "web not-a-hash"
			},
			want: composecli.ReasonCLIFailed,
		},
		{
			name: "an enumeration did not answer",
			apply: func(w *world) {
				w.runErrs["config --networks"] = errCLIFailed
			},
			want: composecli.ReasonCLIFailed,
		},
		{
			// Check 8: `up <service>` creates missing project resources, so an absent one turns a digest
			// refresh into a resource-creating operation.
			name:  "a declared network does not exist",
			apply: func(w *world) { w.facts.Networks = nil },
			want:  composecli.ReasonDeclaredResourceMissing,
		},
		{
			// Present but unprovable is the same answer as absent. Matching by name would let an
			// unrelated object satisfy a gate that exists to prove *this project's* resource is there.
			name: "a network exists but carries another project's Compose labels",
			apply: func(w *world) {
				w.facts.Networks[0].Labels[composelabels.Project] = "shop"
			},
			want: composecli.ReasonDeclaredResourceMissing,
		},
		{
			// An external network is one Compose never creates and never labels, so the label proof
			// cannot apply — but it must still be there, because `up` fails on a missing one rather
			// than creating it.
			name: "a declared external network does not exist",
			apply: func(w *world) {
				w.writeCompose(composeFile +
					"networks:\n  shared:\n    external: true\n    name: proxy\n")
				w.runs["config --networks"] = "default\nshared\n"
			},
			want: composecli.ReasonDeclaredResourceMissing,
		},
		{
			name: "a declared volume does not exist",
			apply: func(w *world) {
				w.runs["config --volumes"] = "data\n"
			},
			want: composecli.ReasonDeclaredResourceMissing,
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			world := newWorld(t)
			testCase.apply(world)

			_, err := world.preflight()
			if err == nil {
				t.Fatalf("preflight passed; want refusal %q", testCase.want)
			}

			if !errors.Is(err, composecli.ErrRefused) {
				t.Errorf("error %v is not a refusal", err)
			}

			reason, ok := composecli.ReasonOf(err)
			if !ok || reason != testCase.want {
				t.Errorf("reason = %q, want %q (%v)", reason, testCase.want, err)
			}
		})
	}
}

// TestPreflightCredentialBranch covers the decision a mounted Docker config actually makes. Every
// other case here runs with no config at all, where an anonymously-resolved image is the only thing
// that can be pulled; this is the branch that decides whether a credentialed pull may proceed.
func TestPreflightCredentialBranch(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		host string
		want composecli.Reason
	}{{
		name: "a credential for the registry the image comes from",
		host: "docker.io",
	}, {
		name: "a credential for a different registry only",
		host: "ghcr.io",
		want: composecli.ReasonNoCredential,
	}}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			world := newWorld(t)
			// Not resolved anonymously, so the config is what decides it.
			world.binding.AnonymouslyResolved = false
			world.opts.DockerConfig = loadDockerConfig(t, testCase.host)

			_, err := world.preflight()

			if testCase.want == "" {
				if err != nil {
					t.Fatalf("preflight: %v", err)
				}

				return
			}

			reason, ok := composecli.ReasonOf(err)
			if !ok || reason != testCase.want {
				t.Errorf("reason = %q, want %q (%v)", reason, testCase.want, err)
			}
		})
	}
}

// TestPreflightDoesNotTurnAnInterruptionIntoAVerdict: a Reason is permanent — it becomes a
// workload's disabled reason and reaches the audit record — so an agent shutting down mid-preflight
// must not be recorded as a statement about the operator's project.
func TestPreflightDoesNotTurnAnInterruptionIntoAVerdict(t *testing.T) {
	t.Parallel()

	world := newWorld(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := composecli.Preflight(ctx, world.opts, world.target, world.binding, world.facts)
	if err == nil {
		t.Fatal("preflight passed on a canceled context")
	}

	reason, ok := composecli.ReasonOf(err)
	if ok {
		t.Errorf("a canceled context was recorded as the refusal %q", reason)
	}
}

// TestPreflightCLIInterruptionIsNotAVerdict: the same rule as the scan's — an invocation that was
// canceled says nothing about Compose or about the project, so it must not arrive as a Reason the
// UI shows as the workload's permanent disabled reason.
func TestPreflightCLIInterruptionIsNotAVerdict(t *testing.T) {
	t.Parallel()

	world := newWorld(t)
	world.runErrs["config --services"] = context.Canceled

	_, err := world.preflight()
	if err == nil {
		t.Fatal("preflight passed on an interrupted invocation")
	}

	reason, ok := composecli.ReasonOf(err)
	if ok {
		t.Errorf("an interrupted invocation was recorded as the refusal %q", reason)
	}
}

// loadDockerConfig writes a minimal, allowlist-clean Docker config holding one inline credential.
func loadDockerConfig(t *testing.T, host string) *composeauth.Config {
	t.Helper()

	dir := t.TempDir()

	// Not a real credential: base64 of "user:pass", which is what an inline auth entry carries.
	body := `{"auths":{"` + host + `":{"auth":"dXNlcjpwYXNz"}}}`

	err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(body), 0o600)
	if err != nil {
		t.Fatalf("write docker config: %v", err)
	}

	loaded, err := composeauth.Load(dir)
	if err != nil {
		t.Fatalf("load docker config: %v", err)
	}

	return loaded
}

// TestCheckDeclaredResourcesReRuns covers the gate that has to be re-checked immediately before the
// command: the project and its containers can be untouched while an operator or a prune removes the
// network out from under the operation.
func TestCheckDeclaredResourcesReRuns(t *testing.T) {
	t.Parallel()

	world := newWorld(t)

	snapshot, err := composecli.CheckDeclaredResources(
		t.Context(), world.opts, world.target, world.facts)
	if err != nil {
		t.Fatalf("declared resources: %v", err)
	}

	// The snapshot is the before-image the postcondition is judged against, so a pass has to hand
	// back the identity of what it proved rather than only the fact that it passed.
	if len(snapshot.Networks) == 0 {
		t.Error("the declared-resource check reported no network identities to compare against")
	}

	world.facts.Networks = nil

	_, err = composecli.CheckDeclaredResources(t.Context(), world.opts, world.target, world.facts)

	reason, ok := composecli.ReasonOf(err)
	if !ok || reason != composecli.ReasonDeclaredResourceMissing {
		t.Errorf("reason = %q, want the missing-resource refusal (%v)", reason, err)
	}
}

// TestBindRefusesWhatItCannotUnderstand: a binding is the set of facts a mutation is authorized
// against, so a schema version this build does not know is refused whole rather than read for the
// fields it recognizes.
func TestBindRefusesWhatItCannotUnderstand(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		request *wire.ComposeRefreshRequest
	}{
		{name: "absent", request: nil},
		{name: "unversioned", request: &wire.ComposeRefreshRequest{}},
		{
			name:    "from a newer controller",
			request: &wire.ComposeRefreshRequest{Version: wire.ComposeRefreshRequestVersion + 1},
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			_, _, err := composecli.Bind(testCase.request)

			reason, ok := composecli.ReasonOf(err)
			if !ok || reason != composecli.ReasonBindingMismatch {
				t.Errorf("reason = %q, want a binding refusal (%v)", reason, err)
			}
		})
	}
}

// TestBindCarriesTheControllersFacts: what the controller decided against arrives intact, including
// the one field the agent may not re-derive.
func TestBindCarriesTheControllersFacts(t *testing.T) {
	t.Parallel()

	target, binding, err := composecli.Bind(&wire.ComposeRefreshRequest{
		Version: wire.ComposeRefreshRequestVersion,
		Project: "media",
		Service: "web",
		Binding: wire.ComposeRefreshBinding{
			ImageRef:            "nginx:1",
			PlatformOS:          "linux",
			PlatformArch:        "amd64",
			RegistryHost:        "docker.io",
			AnonymouslyResolved: true,
		},
	})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}

	if target != (composecli.Target{Project: "media", Service: "web"}) {
		t.Errorf("target = %+v", target)
	}

	want := composecli.Binding{
		ImageRef:            "nginx:1",
		PlatformOS:          "linux",
		PlatformArch:        "amd64",
		RegistryHost:        "docker.io",
		AnonymouslyResolved: true,
	}
	if binding != want {
		t.Errorf("binding = %+v, want %+v", binding, want)
	}
}

// --- harness ----------------------------------------------------------------------------------

type world struct {
	t   *testing.T
	dir string
	// runs maps a canned invocation key to its stdout, and runErrs to a failure. The key is the
	// Compose subcommand and its arguments, which is the only part of the argv a case cares about.
	runs    map[string]string
	runErrs map[string]error
	opts    *composecli.Options
	facts   *composecli.Facts
	target  composecli.Target
	binding composecli.Binding
}

func newWorld(t *testing.T) *world {
	t.Helper()

	dir := t.TempDir()

	w := &world{
		t:   t,
		dir: dir,
		runs: map[string]string{
			"version --short":   "v2.40.0",
			"config --services": "web\n",
			"config --hash web": "web " + theHash,
			"config --networks": "default\n",
			"config --volumes":  "",
		},
		runErrs: map[string]error{},
		target:  composecli.Target{Project: "media", Service: "web"},
		binding: composecli.Binding{
			ImageRef:     "nginx:1",
			PlatformOS:   "linux",
			PlatformArch: "amd64",
			RegistryHost: "docker.io",
			// No Docker config is mounted in these tests, so the passing world is one the
			// controller resolved anonymously. The credential path has its own case.
			AnonymouslyResolved: true,
		},
	}

	w.writeCompose(composeFile)

	w.opts = &composecli.Options{
		Project: config.ComposeProjectConfig{
			ProjectName: "media",
			WorkingDir:  dir,
			ConfigFiles: []string{"compose.yaml"},
		},
		Run:        w.run,
		PluginPath: w.writePlugin(),
	}

	w.facts = &composecli.Facts{
		Networks: []dockerclient.NetworkInfo{{
			NetworkID: "net-1",
			Name:      "media_default",
			Labels: map[string]string{
				composelabels.Project: "media",
				composelabels.Network: "default",
			},
		}},
	}

	w.addInstance("container-1", "nginx:1", theHash, "1")

	return w
}

func (w *world) writeCompose(body string) {
	w.t.Helper()

	err := os.WriteFile(filepath.Join(w.dir, "compose.yaml"), []byte(body), 0o600)
	if err != nil {
		w.t.Fatalf("write compose file: %v", err)
	}
}

// writePlugin puts an executable file where the pinned plugin would be. It is never executed: every
// invocation goes through the stubbed runner.
func (w *world) writePlugin() string {
	w.t.Helper()

	path := filepath.Join(w.dir, "docker-compose")

	err := os.WriteFile(path, []byte("#!/bin/false\n"), 0o600)
	if err != nil {
		w.t.Fatalf("write plugin: %v", err)
	}

	// The execute bit is what makes it resolvable as a plugin; it is never actually run.
	err = os.Chmod(path, 0o700)
	if err != nil {
		w.t.Fatalf("mark plugin executable: %v", err)
	}

	return path
}

func (w *world) addInstance(containerID, imageRef, hash, number string) {
	w.facts.Containers = append(w.facts.Containers, dockerclient.ContainerInfo{
		ContainerID:  containerID,
		Name:         "media-web-" + number,
		ImageRef:     imageRef,
		Status:       "running",
		PlatformOS:   "linux",
		PlatformArch: "amd64",
		Labels: map[string]string{
			composelabels.Project:         "media",
			composelabels.Service:         "web",
			composelabels.ContainerNumber: number,
			composelabels.ConfigHash:      hash,
		},
	})
}

// run is the stubbed Compose CLI. It keys on the subcommand rather than the whole argv, so a case
// says what Compose answered without restating the project identity every invocation carries.
func (w *world) run(_ context.Context, _ string, args ...string) ([]byte, error) {
	key := invocationKey(args)

	err, failing := w.runErrs[key]
	if failing {
		return nil, err
	}

	out, canned := w.runs[key]
	if !canned {
		w.t.Fatalf("unstubbed Compose invocation %q", key)
	}

	return []byte(out), nil
}

// invocationKey reduces an argv to the part a case cares about: everything from the subcommand on.
func invocationKey(args []string) string {
	for idx, arg := range args {
		if arg == "config" || arg == "version" {
			return strings.Join(args[idx:], " ")
		}
	}

	return strings.Join(args, " ")
}

func (w *world) preflight() (*composecli.Result, error) {
	w.t.Helper()

	//nolint:wrapcheck // the caller inspects this refusal directly; wrapping would hide its reason
	return composecli.Preflight(w.t.Context(), w.opts, w.target, w.binding, w.facts)
}

//go:build image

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

package image_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/testsync"
)

// controller is one running container plus the host directory its /data is bound to.
type controller struct {
	name    string
	dataDir string
	baseURL string
}

// startController runs the controller image with dataDir bound at /data and env on top of whatever
// the image itself declares, then waits for it to answer /healthz.
//
// The data directory is world-writable rather than chowned: the image runs as an unprivileged user
// whose UID the test process cannot grant itself, and a bind mount carries the host's ownership
// through. A real deployment mounts a volume, which inherits the image's own ownership instead —
// that difference is what TestControllerImage_WritesIntoAFreshVolume covers, on a volume, where
// the image's own ownership of /data is the only thing that can make the write succeed.
func startController(t *testing.T, env map[string]string, subdirs ...string) *controller {
	t.Helper()

	dataDir := t.TempDir()

	err := os.Chmod(dataDir, 0o777)
	if err != nil {
		t.Fatalf("make the bind mount writable by the image's user: %v", err)
	}

	// The controller creates its database, never the directories above it — a path typo must fail
	// loudly rather than silently produce a new tree. An operator mounting storage at a nested path
	// creates it the same way, by mounting something there.
	for _, subdir := range subdirs {
		path := filepath.Join(dataDir, subdir)

		err = os.MkdirAll(path, 0o777)
		if err != nil {
			t.Fatalf("create the mounted subdirectory %s: %v", path, err)
		}

		err = os.Chmod(path, 0o777)
		if err != nil {
			t.Fatalf("make %s writable by the image's user: %v", path, err)
		}
	}

	name := "runhold-image-test-" + strconv.FormatInt(time.Now().UnixNano(), 36)

	args := make([]string, 0, 8+2*len(env)+1)
	args = append(args,
		"run", "-d",
		"--name", name,
		"-v", dataDir+":/data",
		"-p", "127.0.0.1:0:8080",
	)

	for key, value := range env {
		args = append(args, "-e", key+"="+value)
	}

	args = append(args, controllerImageTag)

	docker(t, args...)

	ctl := &controller{name: name, dataDir: dataDir}

	t.Cleanup(func() {
		// Logs first: a container removed before its output is read takes the reason for any
		// failure with it.
		if t.Failed() {
			logs, _ := dockerErr(t, "logs", name)
			t.Logf("controller logs:\n%s", logs)
		}

		_, _ = dockerErr(t, "rm", "-f", name)
	})

	ctl.baseURL = ctl.readBaseURL(t)
	ctl.waitHealthy(t)

	return ctl
}

// readBaseURL resolves the ephemeral host port Docker assigned to the controller.
func (ctl *controller) readBaseURL(t *testing.T) string {
	t.Helper()

	mapping := docker(t, "port", ctl.name, "8080/tcp")

	// Docker prints one line per address family; the IPv4 line is the one the publish asked for.
	for line := range strings.SplitSeq(mapping, "\n") {
		address := strings.TrimSpace(line)
		if strings.HasPrefix(address, "127.0.0.1:") {
			return "http://" + address
		}
	}

	t.Fatalf("no published 127.0.0.1 address for %s: %s", ctl.name, mapping)

	return ""
}

// restart stops and starts the container, and waits for it to serve again. The same container, not
// a new one: what is under test is that its state survived the process, and a recreate would test
// the volume rather than the image.
func (ctl *controller) restart(t *testing.T) {
	t.Helper()

	docker(t, "restart", ctl.name)

	ctl.baseURL = ctl.readBaseURL(t)
	ctl.waitHealthy(t)
}

// waitHealthy blocks until the controller answers /healthz, or fails the test.
//
// Polled here rather than through testsync.WaitFor because the failure is the interesting part: a
// controller that never came up is diagnosed from its own logs, and the shared helper can only say
// that a condition did not hold.
func (ctl *controller) waitHealthy(t *testing.T) {
	t.Helper()

	deadline := time.Now().Add(startTimeout)

	for time.Now().Before(deadline) {
		resp, err := ctl.get(t, "/healthz")
		if err == nil {
			_ = resp.Body.Close()

			if resp.StatusCode == http.StatusOK {
				return
			}
		}

		time.Sleep(pollInterval)
	}

	logs, _ := dockerErr(t, "logs", ctl.name)
	t.Fatalf("%s never answered /healthz within %s:\n%s", ctl.name, startTimeout, logs)
}

// get issues one request against the running controller.
func (ctl *controller) get(t *testing.T, path string) (*http.Response, error) {
	t.Helper()

	return ctl.request(t, http.MethodGet, path)
}

// request issues one request of any method; the API needs no body for what these tests drive.
func (ctl *controller) request(t *testing.T, method, path string) (*http.Response, error) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, method, ctl.baseURL+path, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("build %s %s: %w", method, path, err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", method, path, err)
	}

	return resp, nil
}

// auditRunIDs returns the run IDs the audit log holds for one audited action name.
func (ctl *controller) auditRunIDs(t *testing.T, action string) []string {
	t.Helper()

	resp, err := ctl.get(t, "/api/audit?action="+action)
	if err != nil {
		t.Fatalf("read the audit log: %v", err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/audit = %d, want 200", resp.StatusCode)
	}

	var body struct {
		Events []struct {
			RunID string `json:"runId"`
		} `json:"events"`
	}

	err = json.NewDecoder(resp.Body).Decode(&body)
	if err != nil {
		t.Fatalf("decode the audit log: %v", err)
	}

	runIDs := make([]string, 0, len(body.Events))
	for _, event := range body.Events {
		runIDs = append(runIDs, event.RunID)
	}

	return runIDs
}

// TestControllerImage_RunsUnprivilegedAndPersistsItsDatabase is the primary smoke test, and it
// deliberately overrides nothing about storage: the only environment variable it sets is the auth
// mode, which has no default and without which the controller refuses to start. Everything about
// where the database goes therefore comes from the image, so a missing or misspelled
// RUNHOLD_DB__PATH fails here rather than in someone's deployment.
func TestControllerImage_RunsUnprivilegedAndPersistsItsDatabase(t *testing.T) {
	t.Parallel()

	ctl := startController(t, map[string]string{"RUNHOLD_AUTH__MODE": "none"})

	assertUnprivileged(t, ctl)
	assertServesUI(t, ctl)

	// The database is where the image says it is, and SQLite is running in WAL mode — which is
	// what makes the write-ahead log a fact about the deployment rather than a detail: a read-only
	// or wrongly-owned directory produces neither file.
	dbPath := filepath.Join(ctl.dataDir, "runhold.db")
	assertFileExists(t, dbPath, "the database at the image's own RUNHOLD_DB__PATH")
	assertFileExists(t, dbPath+"-wal", "SQLite's write-ahead log beside the database")

	// A maintenance run is the mutation that needs nothing else deployed: it finds no targets on a
	// controller with no agents, and records one job.run audit event for having been asked.
	resp, err := ctl.request(t, http.MethodPost, "/api/jobs/digest-refresh/run")
	if err != nil {
		t.Fatalf("trigger a maintenance run: %v", err)
	}

	_ = resp.Body.Close()

	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("POST /api/jobs/digest-refresh/run = %d, want 202", resp.StatusCode)
	}

	before := waitForAudit(t, ctl)

	// Restarted rather than recreated: the question is whether this container's own writes outlive
	// its process, which is what an operator's upgrade does to it.
	ctl.restart(t)

	after := ctl.auditRunIDs(t, "job.run")
	if len(after) != len(before) || (len(after) > 0 && after[0] != before[0]) {
		t.Errorf("the audit log did not survive a restart: before %v, after %v", before, after)
	}
}

// TestControllerImage_HonoursAnExplicitDatabasePath: the image's own path is a default, not a
// constraint. An operator who mounts storage elsewhere — a subdirectory per instance, a different
// volume layout — sets RUNHOLD_DB__PATH, and the image must follow it rather than the ENV it ships.
func TestControllerImage_HonoursAnExplicitDatabasePath(t *testing.T) {
	t.Parallel()

	ctl := startController(t, map[string]string{
		"RUNHOLD_AUTH__MODE": "none",
		"RUNHOLD_DB__PATH":   "/data/instance-b/runhold.db",
	}, "instance-b")

	assertFileExists(t,
		filepath.Join(ctl.dataDir, "instance-b", "runhold.db"),
		"the database at the overridden RUNHOLD_DB__PATH",
	)

	// And nothing at the image's default, which would mean the override was read and then ignored.
	_, err := os.Stat(filepath.Join(ctl.dataDir, "runhold.db"))
	if err == nil {
		t.Error("a database was created at the image's default path despite the override")
	}
}

// assertUnprivileged checks both halves of "non-root": what the image declares, and what the kernel
// sees. The declaration alone would keep passing if the process were somehow started as someone
// else, and the process alone would keep passing on an image whose USER is a name that happens to
// resolve to an unprivileged account today.
//
// The two are asserted differently on purpose. The declaration must be exactly the unprivileged
// identity the image is built around, but the running process is only required to be non-root: a
// daemon with userns-remap maps the container's UID to a host UID somewhere above its subuid base,
// and docker top reports that host-side number, so an exact match would fail there on a correct
// image.
func assertUnprivileged(t *testing.T, ctl *controller) {
	t.Helper()

	declared := docker(t, "image", "inspect", controllerImageTag, "--format", "{{.Config.User}}")

	uid, _, _ := strings.Cut(declared, ":")

	numeric, err := strconv.Atoi(uid)
	if err != nil {
		t.Fatalf("the image declares USER %q, which is not a numeric UID: a name depends on a "+
			"passwd entry that a base image is free to change", declared)
	}

	if numeric == 0 {
		t.Fatalf("the image declares USER %q, which is root", declared)
	}

	// docker top reports the host-side owner of each process. The uid column is asked for rather
	// than user because ps resolves a name whenever the host's passwd file happens to define one
	// for this ID, and the fact under test is the number. pid is asked for alongside it because
	// docker top refuses a ps format without it.
	running := docker(t, "top", ctl.name, "-o", "pid,uid")

	uids := processUIDs(t, running)
	if len(uids) == 0 {
		t.Fatalf("docker top reported no processes for %s:\n%s", ctl.name, running)
	}

	for _, got := range uids {
		if got == 0 {
			t.Errorf("a controller process runs as root rather than the declared UID %d:\n%s",
				numeric, running)
		}
	}
}

// processUIDs parses the numeric UID column out of `docker top -o pid,uid` output, which is one
// header line followed by one line per process.
func processUIDs(t *testing.T, top string) []int {
	t.Helper()

	lines := strings.Split(top, "\n")
	if len(lines) < 2 {
		t.Fatalf("docker top printed no process lines:\n%s", top)
	}

	uids := make([]int, 0, len(lines)-1)

	for _, line := range lines[1:] {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}

		uid, err := strconv.Atoi(fields[1])
		if err != nil {
			t.Fatalf("docker top printed a non-numeric UID %q:\n%s", fields[1], top)
		}

		uids = append(uids, uid)
	}

	return uids
}

// spaMountElement is the element web/index.html mounts the Vue app on. A built index.html keeps it
// verbatim, so finding it in the response is finding the SPA rather than a 404 page or an empty embed.
const spaMountElement = `<div id="app"></div>`

// assertServesUI checks that the root path serves the embedded SPA. /healthz answers from a binary
// with nothing embedded at all, so without this an image that shipped no UI passed every other test.
func assertServesUI(t *testing.T, ctl *controller) {
	t.Helper()

	resp, err := ctl.get(t, "/")
	if err != nil {
		t.Fatalf("request the UI: %v", err)
	}

	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read the UI response: %v", err)
	}

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET / = %d, want 200:\n%s", resp.StatusCode, body)
	}

	if !strings.Contains(string(body), spaMountElement) {
		t.Fatalf("GET / does not serve the SPA: no %s in the response:\n%s", spaMountElement, body)
	}
}

// assertFileExists fails when path is missing, naming what was expected there.
func assertFileExists(t *testing.T, path, what string) {
	t.Helper()

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("%s is missing at %s: %v", what, path, err)
	}

	if info.IsDir() {
		t.Fatalf("%s at %s is a directory", what, path)
	}
}

// waitForAudit waits for the triggered maintenance run to be recorded, and returns the run IDs the
// audit log holds. The run is asynchronous, so the row appears shortly after the 202.
func waitForAudit(t *testing.T, ctl *controller) []string {
	t.Helper()

	var runIDs []string

	testsync.WaitFor(t, startTimeout, "the maintenance run to be recorded", func() bool {
		runIDs = ctl.auditRunIDs(t, "job.run")

		return len(runIDs) > 0
	})

	return runIDs
}

// TestControllerImage_WritesIntoAFreshVolume is the deployment the examples actually describe: a
// named volume, nothing chowned by hand. Docker initializes a fresh volume from the image's own
// /data, so the directory's ownership inside the image is the only thing that lets an unprivileged
// controller create a database there — a root-owned /data would leave the container crash-looping
// on "unable to open database file", which is exactly what the bind-mounted tests above cannot see.
func TestControllerImage_WritesIntoAFreshVolume(t *testing.T) {
	t.Parallel()

	volume := "runhold-image-test-vol-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	name := "runhold-image-test-" + strconv.FormatInt(time.Now().UnixNano(), 36)

	docker(t, "volume", "create", volume)

	t.Cleanup(func() {
		_, _ = dockerErr(t, "rm", "-f", name)
		_, _ = dockerErr(t, "volume", "rm", "-f", volume)
	})

	docker(t, "run", "-d",
		"--name", name,
		"-v", volume+":/data",
		"-p", "127.0.0.1:0:8080",
		"-e", "RUNHOLD_AUTH__MODE=none",
		controllerImageTag,
	)

	ctl := &controller{name: name}
	ctl.baseURL = ctl.readBaseURL(t)

	// Answering at all is the assertion: the controller opens its database before it listens, so a
	// volume it cannot write to never gets this far.
	ctl.waitHealthy(t)

	// And the image asks for that volume itself, so an operator who mounts nothing still gets one
	// rather than a database in the container's writable layer.
	declared := docker(
		t,
		"image",
		"inspect",
		controllerImageTag,
		"--format",
		"{{json .Config.Volumes}}",
	)
	if !strings.Contains(declared, "/data") {
		t.Errorf("the image declares volumes %s, want /data among them", declared)
	}
}

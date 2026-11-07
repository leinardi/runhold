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

package toolchain_test

import (
	"regexp"
	"strings"
	"testing"
)

// auditDepsSnippet is the makefile snippet that defines the dependency audit.
const auditDepsSnippet = ".mk/audit-deps.mk"

// TestGovulncheckIsPinned pins that the scanner is fetched at a fixed version. An unpinned
// go run @latest would make two runs of the same commit mean different things, and would fetch
// whatever the proxy serves on the day a release is cut.
func TestGovulncheckIsPinned(t *testing.T) {
	t.Parallel()

	snippet := readRepoFile(t, auditDepsSnippet)

	pin := regexp.MustCompile(`GOVULNCHECK_VERSION \?= (v\d+\.\d+\.\d+)`).
		FindStringSubmatch(snippet)
	if pin == nil {
		t.Fatalf("%s does not pin GOVULNCHECK_VERSION to an exact version:\n%s",
			auditDepsSnippet, snippet)
	}

	if strings.Contains(snippet, "govulncheck@latest") {
		t.Errorf("%s runs govulncheck@latest somewhere despite pinning %s",
			auditDepsSnippet, pin[1])
	}

	if !strings.Contains(snippet, "golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)") {
		t.Errorf("%s does not run govulncheck at the pinned version:\n%s",
			auditDepsSnippet, snippet)
	}
}

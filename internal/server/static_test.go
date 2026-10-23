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

package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

const testIndex = `<!doctype html><title>Runhold</title><script type="module" src="/assets/index-abc.js"></script>`

func testDist() fstest.MapFS {
	return fstest.MapFS{
		"index.html":           {Data: []byte(testIndex)},
		"favicon.svg":          {Data: []byte("<svg/>")},
		"assets/index-abc.js":  {Data: []byte("console.log(1)")},
		"assets/index-abc.css": {Data: []byte("body{}")},
	}
}

func serveStatic(t *testing.T, distFS fstest.MapFS, path string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, path, http.NoBody)
	rec := httptest.NewRecorder()
	spaHandlerFS(distFS).ServeHTTP(rec, req)

	return rec
}

// QA-41: a directory is not a page. /assets/ used to answer with a listing of every file in the
// build; it now falls back to the SPA like any path that names no file.
func TestSPA_DirectoryFallsBackToTheApp(t *testing.T) {
	t.Parallel()

	for _, path := range []string{"/assets/", "/assets", "/", "/workloads/svc-1", "/index.html"} {
		rec := serveStatic(t, testDist(), path)

		if rec.Code != http.StatusOK || rec.Body.String() != testIndex {
			t.Errorf(
				"GET %s: status %d, body %q; want the SPA's index",
				path,
				rec.Code,
				rec.Body.String(),
			)
		}

		if strings.Contains(rec.Body.String(), "index-abc.css") {
			t.Errorf("GET %s listed the directory", path)
		}
	}
}

// QA-42: hashed assets are cacheable for good; the HTML naming them must be revalidated, and it
// carries the CSP.
func TestSPA_CacheHeadersAndCSP(t *testing.T) {
	t.Parallel()

	asset := serveStatic(t, testDist(), "/assets/index-abc.js")
	if got := asset.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Errorf("asset Cache-Control = %q", got)
	}

	if asset.Body.String() != "console.log(1)" {
		t.Errorf("asset body = %q", asset.Body.String())
	}

	for _, path := range []string{"/", "/settings"} {
		page := serveStatic(t, testDist(), path)

		if got := page.Header().Get("Cache-Control"); got != "no-cache" {
			t.Errorf("GET %s Cache-Control = %q, want no-cache", path, got)
		}

		csp := page.Header().Get("Content-Security-Policy")
		for _, directive := range []string{
			"default-src 'self'", "script-src 'self';", "frame-ancestors 'none'", "object-src 'none'",
		} {
			if !strings.Contains(csp, directive) {
				t.Errorf("GET %s CSP %q lacks %q", path, csp, directive)
			}
		}

		if !strings.HasPrefix(page.Header().Get("Content-Type"), "text/html") {
			t.Errorf("GET %s Content-Type = %q", path, page.Header().Get("Content-Type"))
		}
	}

	if got := serveStatic(t, testDist(), "/favicon.svg").Header().Get("Cache-Control"); got != "" {
		t.Errorf("an unhashed file outside /assets/ got Cache-Control %q", got)
	}
}

// A build with no index.html (web/dist holds only .gitkeep until make web-build) answers 404, not
// a listing of whatever the directory does hold.
func TestSPA_MissingIndexIsNotFound(t *testing.T) {
	t.Parallel()

	rec := serveStatic(t, fstest.MapFS{".gitkeep": {Data: nil}}, "/")
	if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), ".gitkeep") {
		t.Errorf("status %d, body %q; want 404 without a listing", rec.Code, rec.Body.String())
	}
}

// QA-78: a module request for an asset this build does not have is a page from an older build. A
// 404 lets the console recognize a stale chunk; the SPA's HTML in its place fails as a MIME error.
// The miss is not cached, so it cannot outlive the deployment that caused it.
func TestSPA_MissingAssetIsNotFound(t *testing.T) {
	t.Parallel()

	for _, path := range []string{"/assets/index-old.js", "/assets/chunks/gone.css", "/assets/../assets/x.js"} {
		rec := serveStatic(t, testDist(), path)

		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s: status %d, want 404", path, rec.Code)
		}

		if rec.Body.String() == testIndex {
			t.Errorf("GET %s answered with the SPA's index", path)
		}

		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("GET %s Cache-Control = %q, want no-store", path, got)
		}

		if got := rec.Header().Get("Content-Security-Policy"); got != "" {
			t.Errorf("GET %s carried the page CSP %q", path, got)
		}
	}
}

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
	"bytes"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	webstatic "github.com/leinardi/runhold/web"
)

const (
	// assetCacheControl is for /assets/: Vite names every file there after a hash of its content,
	// so a name never changes meaning and the browser may keep it for good.
	assetCacheControl = "public, max-age=31536000, immutable"
	// indexCacheControl is for the SPA's HTML, which names the current assets: the browser may keep
	// a copy but must revalidate it, or an upgrade would leave it loading assets that are gone.
	indexCacheControl = "no-cache"
	// missingAssetCacheControl is for a miss under /assets/. The miss is usually a tab still running
	// the previous build after an upgrade; caching the answer would outlive the deployment that
	// caused it.
	missingAssetCacheControl = "no-store"

	assetsPrefix = "assets/"

	// contentSecurityPolicy is sent with the SPA's HTML. The bundle has no inline script, so
	// script-src is 'self' alone; style-src allows inline styles because Vue's style bindings and
	// xterm.js both write style attributes. connect-src 'self' covers the same-origin WebSockets.
	contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
		"img-src 'self' data:; font-src 'self'; connect-src 'self'; frame-ancestors 'none'; " +
		"base-uri 'none'; form-action 'self'; object-src 'none'"

	indexFile = "index.html"
)

// spaHandler serves the embedded Vue SPA.
func spaHandler() http.Handler {
	distFS, err := fs.Sub(webstatic.StaticFS, "dist")
	if err != nil {
		// Should never happen — dist/ is always embedded.
		panic("static: sub dist: " + err.Error())
	}

	return spaHandlerFS(distFS)
}

// spaHandlerFS serves distFS as the SPA. A path naming a file serves that file. A path under
// /assets/ that names no file is a 404: it is a module or stylesheet request from a page built
// against other assets, and answering it with index.html hands the browser HTML where it expected
// JavaScript, which fails as a MIME error the console cannot recognize as a stale build. Every other
// path — a client-side route, or a directory, whose listing would only enumerate the build — serves
// index.html so Vue Router can handle it.
func spaHandlerFS(distFS fs.FS) http.Handler {
	fileServer := http.FileServer(http.FS(distFS))

	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		name := strings.TrimPrefix(path.Clean("/"+req.URL.Path), "/")
		isAsset := strings.HasPrefix(name, assetsPrefix)

		if isAsset && !isFile(distFS, name) {
			resp.Header().Set("Cache-Control", missingAssetCacheControl)
			http.NotFound(resp, req)

			return
		}

		if name == "" || name == indexFile || !isFile(distFS, name) {
			serveIndex(resp, req, distFS)

			return
		}

		if isAsset {
			resp.Header().Set("Cache-Control", assetCacheControl)
		}

		fileServer.ServeHTTP(resp, req)
	})
}

func isFile(distFS fs.FS, name string) bool {
	info, err := fs.Stat(distFS, name)

	return err == nil && !info.IsDir()
}

// serveIndex answers with index.html itself rather than through the file server, which would
// redirect a request for it and list the directory when it is missing.
func serveIndex(resp http.ResponseWriter, req *http.Request, distFS fs.FS) {
	page, err := fs.ReadFile(distFS, indexFile)
	if err != nil {
		http.NotFound(resp, req)

		return
	}

	resp.Header().Set("Cache-Control", indexCacheControl)
	resp.Header().Set("Content-Security-Policy", contentSecurityPolicy)
	http.ServeContent(resp, req, indexFile, time.Time{}, bytes.NewReader(page))
}

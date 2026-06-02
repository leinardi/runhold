/*
 * This file is part of DriftLock.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * DriftLock is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * DriftLock is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with DriftLock.  If not, see <http://www.gnu.org/licenses/>.
 */

package server

import (
	"io/fs"
	"net/http"
	"strings"

	webstatic "github.com/leinardi/driftlock/web"
)

// spaHandler serves the embedded Vue SPA. Any path that does not correspond to
// an existing file in the embedded FS falls back to index.html so Vue Router
// can handle client-side routing for deep-links.
func spaHandler() http.Handler {
	distFS, err := fs.Sub(webstatic.StaticFS, "dist")
	if err != nil {
		// Should never happen — dist/ is always embedded.
		panic("static: sub dist: " + err.Error())
	}

	fileServer := http.FileServer(http.FS(distFS))

	return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		// Strip trailing slash for non-root paths to avoid double redirects.
		urlPath := strings.TrimSuffix(req.URL.Path, "/")
		if urlPath == "" {
			urlPath = "/"
		}

		// Attempt to open the file; fall back to index.html on miss.
		file, err := distFS.Open(strings.TrimPrefix(urlPath, "/"))
		if err != nil {
			req = req.Clone(req.Context())
			req.URL.Path = "/"
			fileServer.ServeHTTP(resp, req)

			return
		}

		_ = file.Close()

		fileServer.ServeHTTP(resp, req)
	})
}

//go:build linux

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
	"errors"
	"io/fs"
	"os"
	"syscall"
	"time"
)

// stampOf stamps the file at path, following symlinks. A file that does not exist has a valid
// stamp -- its appearance is a change -- while any other failure is uncacheable: ok is false and
// nothing may be reused on its strength.
func stampOf(path string) (fileStamp, bool) {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fileStamp{}, true
		}

		return fileStamp{}, false
	}

	sys, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fileStamp{}, false
	}

	return fileStamp{
		exists: true,
		dev:    sys.Dev,
		ino:    sys.Ino,
		size:   info.Size(),
		mode:   info.Mode(),
		mtime:  info.ModTime(),
		ctime:  time.Unix(sys.Ctim.Unix()),
	}, true
}

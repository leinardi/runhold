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
 *
 */

use super::*;

/// `formatBytes`'s decimal units and one decimal, values from a Go run.
#[test]
fn format_bytes_matches_go() {
    for (bytes, want) in [
        (0, "0 B"),
        (999, "999 B"),
        (1000, "1.0 KB"),
        (1250, "1.2 KB"),
        (1350, "1.4 KB"),
        (4_700_000_000, "4.7 GB"),
        (2_000_000_000, "2.0 GB"),
        (999_950_000, "1000.0 MB"),
        (u64::MAX, "18446.7 PB"),
    ] {
        assert_eq!(format_bytes(bytes), want, "{bytes}");
    }
}

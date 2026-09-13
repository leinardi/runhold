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

package checkmodel

// Release-status vocabulary.  These are wire values: they are persisted, projected and rendered
// as-is, and image_release_checks.status enforces every one of them but ReleaseStatusDisabled.
const (
	// ReleaseStatusNone means the repository publishes nothing newer than the running tag.
	ReleaseStatusNone = "none"
	// ReleaseStatusPatchAvailable, MinorAvailable and MajorAvailable name the highest kind found.
	ReleaseStatusPatchAvailable = "patch-available"
	ReleaseStatusMinorAvailable = "minor-available"
	ReleaseStatusMajorAvailable = "major-available"
	// ReleaseStatusSchemeNotUnderstood means the running tag is not a version this scheme reads —
	// "latest", a build date, a naming convention Runhold has no rule for. It is a fact about the
	// repository, not a failure.
	ReleaseStatusSchemeNotUnderstood = "scheme-not-understood"
	// ReleaseStatusCheckFailed means Runhold could not find out. Distinct from none, which asserts
	// there is nothing newer.
	ReleaseStatusCheckFailed = "check-failed"
	// ReleaseStatusDigestPinned means the reference names a digest and no tag, so there is no
	// version to compare and no tag list is fetched.
	ReleaseStatusDigestPinned = "digest-pinned"
	// ReleaseStatusDisabled is derived per target at projection time and never persisted: the
	// release row is keyed by image reference, and one reference can be used by targets whose
	// policies disagree.
	ReleaseStatusDisabled = "disabled"
)

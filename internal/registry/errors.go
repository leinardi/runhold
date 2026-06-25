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

package registry

import (
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
)

// Sentinel errors for classified registry failures.
// Callers use errors.Is to distinguish them.
var (
	// ErrAuthFailed is returned when the registry responds with HTTP 401.
	ErrAuthFailed = errors.New("registry auth failed")
	// ErrForbidden is returned when the registry responds with HTTP 403.
	ErrForbidden = errors.New("registry token lacks pull permission")
	// ErrNotFound is returned when the repository or tag does not exist (HTTP 404).
	ErrNotFound = errors.New("repository or tag not found")
	// ErrRateLimited is returned when the registry rate-limits the request (HTTP 429).
	ErrRateLimited = errors.New("registry rate limit reached")
	// ErrTLS is returned when the registry certificate is not trusted.
	ErrTLS = errors.New("registry certificate not trusted")
	// ErrManifestMismatch is returned when the image index has no manifest for the
	// requested platform.
	ErrManifestMismatch = errors.New("no image manifest for this platform")
	// ErrTransport is returned for unclassified transport / network errors.
	ErrTransport = errors.New("registry transport error")
)

// classifyError wraps err in one of the sentinel errors above so callers can
// use errors.Is without parsing error strings.
func classifyError(err error) error {
	var transportErr *transport.Error
	if errors.As(err, &transportErr) {
		return classifyHTTPError(transportErr.StatusCode, err)
	}

	var urlErr *url.Error
	if errors.As(err, &urlErr) && isTLSError(urlErr.Err) {
		return fmt.Errorf("%w: %w", ErrTLS, err)
	}

	return fmt.Errorf("%w: %w", ErrTransport, err)
}

func classifyHTTPError(statusCode int, err error) error {
	switch statusCode {
	case http.StatusUnauthorized:
		return fmt.Errorf("%w: %w", ErrAuthFailed, err)
	case http.StatusForbidden:
		return fmt.Errorf("%w: %w", ErrForbidden, err)
	case http.StatusNotFound:
		return fmt.Errorf("%w: %w", ErrNotFound, err)
	case http.StatusTooManyRequests:
		return fmt.Errorf("%w: %w", ErrRateLimited, err)
	default:
		return fmt.Errorf("%w: %w", ErrTransport, err)
	}
}

// isTLSError detects x509 certificate validation errors wrapped inside a url.Error.
func isTLSError(err error) bool {
	var certInvalid x509.CertificateInvalidError
	if errors.As(err, &certInvalid) {
		return true
	}

	var unknownAuth x509.UnknownAuthorityError

	return errors.As(err, &unknownAuth)
}

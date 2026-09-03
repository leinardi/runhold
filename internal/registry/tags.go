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
	"context"
	"fmt"
	"net/http"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/remote"

	"github.com/leinardi/runhold/internal/image"
)

const (
	// defaultTagHardLimit is the number of tags beyond which a repository is
	// reported as failed rather than listed.  It is a memory bound, not a
	// preference: pagination stops as soon as it is exceeded, so a repository
	// with hundreds of thousands of tags is never fully downloaded.
	defaultTagHardLimit = 50000

	// tagPageSize is the page size requested from the registry.  Asking for a
	// page size at all is what makes an early stop possible — a registry that
	// answers one unbounded page leaves nothing to stop.
	tagPageSize = 1000

	// maxTagPageBytes caps one tag-list response body.  The hard limit bounds
	// how many pages are read; this bounds how large one page can be, so a
	// registry that ignores the page size cannot exhaust memory in one reply.
	maxTagPageBytes = 8 << 20

	// maxTagPages bounds the pagination loop itself.  The tag limit alone does
	// not: a registry that keeps advertising a next page while returning tags
	// Runhold already has never grows the accumulated count, so nothing would
	// ever trip it.  At the requested page size this is far more than any honest
	// repository needs to reach the hard limit.
	maxTagPages = 1000
)

// ErrTagListTooLarge is returned when a repository publishes more tags than the
// configured hard limit.  It classifies as a transport failure: nothing is wrong
// with Runhold's credentials or with the reference, the answer is simply too big
// to hold, and the operator sees the repository and the limit in the detail.
var ErrTagListTooLarge = fmt.Errorf("%w: tag list exceeds the configured hard limit", ErrTransport)

// ListTags returns every tag the repository behind ref publishes.
//
// The list is paginated deliberately: remote.List would materialize the whole
// list before returning, which for a Docker Hub library repository means tens of
// thousands of tags with no opportunity to stop.  Reading page by page lets the
// hard limit bound memory rather than only bounding what gets persisted.  The
// list is either complete or an error — a truncated list would be indis-
// tinguishable from a repository that really has that few tags, and release
// detection would then report "nothing newer" with confidence.
//
// Runhold never shells out to the Docker CLI for this (images.md §9.10.5): the
// registry API is the source, and the CLI would bring a credential path Runhold
// does not control.
func (rc *registryClient) ListTags(ctx context.Context, ref image.Ref) ([]string, error) {
	repo, err := name.NewRepository(ref.Registry + "/" + ref.Repository)
	if err != nil {
		return nil, fmt.Errorf("parse repository: %w", err)
	}

	auth := authn.Anonymous
	matched := false

	if rc.creds != nil {
		auth, matched = rc.creds.AuthFor(ref.Registry)
	}

	puller, err := remote.NewPuller(
		remote.WithAuth(auth),
		remote.WithPageSize(tagPageSize),
		remote.WithTransport(rc.throttled(
			ref.Registry,
			ClassTags,
			&cappedTransport{base: remote.DefaultTransport, maxBytes: maxTagPageBytes},
		)),
	)
	if err != nil {
		return nil, classifyError(err, matched, ref.Registry)
	}

	lister, err := rc.openLister(ctx, puller, repo, ref.Registry, matched)
	if err != nil {
		return nil, err
	}

	limit := rc.tagHardLimit
	if limit <= 0 {
		limit = defaultTagHardLimit
	}

	tags := make([]string, 0, tagPageSize)

	for pages := 0; lister.HasNext(); pages++ {
		if pages >= maxTagPages {
			return nil, fmt.Errorf(
				"%w: %s served more than %d pages",
				ErrTagListTooLarge,
				repo.Name(),
				maxTagPages,
			)
		}

		page, pageErr := rc.nextPage(ctx, lister, ref.Registry, matched)
		if pageErr != nil {
			return nil, pageErr
		}

		// A page that carries no tags and still promises another one is a
		// registry making no progress.  Continuing would loop until the page cap
		// while holding registry capacity; stopping with what has accumulated
		// would report a partial list as complete.
		if len(page.Tags) == 0 && lister.HasNext() {
			return nil, fmt.Errorf(
				"%w: %s advertised another tag-list page after an empty one",
				ErrTransport,
				repo.Name(),
			)
		}

		tags = append(tags, page.Tags...)

		if len(tags) > limit {
			return nil, fmt.Errorf(
				"%w: %s lists more than %d tags",
				ErrTagListTooLarge,
				repo.Name(),
				limit,
			)
		}
	}

	return tags, nil
}

// openLister fetches the first page, which is the request that go-container-
// registry performs when the lister is created.
func (rc *registryClient) openLister(
	ctx context.Context,
	puller *remote.Puller,
	repo name.Repository,
	host string,
	matched bool,
) (*remote.Lister, error) {
	release, err := rc.gates.acquire(ctx, host)
	if err != nil {
		return nil, err
	}
	defer release()

	lister, err := puller.Lister(ctx, repo)
	if err != nil {
		return nil, classifyError(err, matched, host)
	}

	return lister, nil
}

// nextPage fetches one page while holding a slot on the registry host, and gives
// the slot back before the next one.  Holding a slot for a whole listing would
// turn a load bound into starvation: two concurrent listings would occupy both
// of a host's slots for tens of sequential round-trips, and the digest
// resolution a same-reference refresh performs immediately beforehand would
// queue behind them — which is exactly what release detection must never do to
// a refresh (images.md §9.10, edge-cases.md §15.6).
func (rc *registryClient) nextPage(
	ctx context.Context,
	lister *remote.Lister,
	host string,
	matched bool,
) (*remote.Tags, error) {
	release, err := rc.gates.acquire(ctx, host)
	if err != nil {
		return nil, err
	}
	defer release()

	page, err := lister.Next(ctx)
	if err != nil {
		return nil, classifyError(err, matched, host)
	}

	return page, nil
}

// cappedTransport bounds how much of one response body is ever read.  A registry
// that answers a paginated request with an unbounded body would otherwise be
// able to exhaust the controller's memory in a single reply, which no page limit
// upstream of the transport can prevent.
type cappedTransport struct {
	base     http.RoundTripper
	maxBytes int64
}

func (ct *cappedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := ct.base.RoundTrip(req)
	if err != nil {
		return resp, err //nolint:wrapcheck // transport errors are classified by the caller
	}

	if resp.Body != nil {
		// A nil ResponseWriter is the documented client-side use: the writer is
		// only consulted to notify a server that a request body was too large.
		resp.Body = http.MaxBytesReader(nil, resp.Body, ct.maxBytes)
	}

	return resp, nil
}

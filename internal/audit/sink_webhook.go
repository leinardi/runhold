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

package audit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/leinardi/runhold/internal/config"
)

// errWebhookNonSuccess is returned when an audit webhook responds with a non-2xx status.
var errWebhookNonSuccess = errors.New("audit webhook returned non-success status")

// webhookSink POSTs each audit event as JSON to a configured URL, with an optional bearer token.
type webhookSink struct {
	url    string
	target string // url with any credentials stripped — safe to expose on /readyz and in logs
	token  string
	client *http.Client
}

func newWebhookSink(cfg *config.AuditSinkConfig) (*webhookSink, error) {
	token, err := readSinkToken(cfg.TokenFile)
	if err != nil {
		return nil, fmt.Errorf("audit webhook sink: %w", err)
	}

	return &webhookSink{
		url:    cfg.URL,
		target: redactURL(cfg.URL),
		token:  token,
		client: &http.Client{},
	}, nil
}

// redactURL strips userinfo (credentials), query string, and fragment from a URL so it is safe
// to surface in status pages and logs (security.md §5.7) — a webhook token is just as often
// passed as a query parameter (?token=...) as it is via basic-auth userinfo, and /readyz is
// unauthenticated. Config load already rejects userinfo-carrying URLs; this is defense in depth.
func redactURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return raw
	}

	if parsed.User == nil && parsed.RawQuery == "" && parsed.Fragment == "" {
		return raw
	}

	parsed.User = nil
	parsed.RawQuery = ""
	parsed.Fragment = ""

	return parsed.String()
}

func (*webhookSink) Name() string { return sinkTypeWebhook }

func (s *webhookSink) Target() string { return s.target }

func (s *webhookSink) Deliver(ctx context.Context, evt *Event) error {
	body, err := json.Marshal(newSinkPayload(evt))
	if err != nil {
		return fmt.Errorf("marshal audit webhook payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build audit webhook request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	if s.token != "" {
		req.Header.Set("Authorization", "Bearer "+s.token)
	}

	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("send audit webhook to %s: %w", s.target, err)
	}
	defer resp.Body.Close()

	_, _ = io.Copy(io.Discard, resp.Body)

	if resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf(
			"audit webhook %s returned status %d: %w",
			s.target,
			resp.StatusCode,
			errWebhookNonSuccess,
		)
	}

	return nil
}

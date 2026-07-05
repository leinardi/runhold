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

package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/leinardi/runhold/internal/config"
)

const webhookChannelName = "webhook"

// webhookPayload is the JSON body POSTed to the configured webhook URL. Fields are limited to
// identifiers, event, summary, and a UI link (notifications.md "Security" payload hygiene).
type webhookPayload struct {
	Event        string    `json:"event"`
	Severity     string    `json:"severity"`
	ResourceType string    `json:"resourceType"`
	ResourceID   string    `json:"resourceId"`
	Summary      string    `json:"summary"`
	Link         string    `json:"link,omitempty"`
	OccurredAt   time.Time `json:"occurredAt"`
}

// WebhookChannel delivers notifications as a JSON POST to a configured URL, with an optional
// bearer token (notifications.md "Notification Channels").
type WebhookChannel struct {
	url     string
	token   string
	timeout time.Duration
	client  *http.Client
}

// NewWebhookChannel builds a WebhookChannel from config, reading the bearer token from
// cfg.TokenFile when set (notifications.md "Security": secrets via Docker secrets, never inline).
func NewWebhookChannel(
	cfg config.WebhookChannelConfig,
	timeout time.Duration,
) (*WebhookChannel, error) {
	token, err := readSecretFile(cfg.TokenFile)
	if err != nil {
		return nil, fmt.Errorf("webhook channel: %w", err)
	}

	return &WebhookChannel{
		url:     cfg.URL,
		token:   token,
		timeout: channelTimeout(timeout),
		client:  &http.Client{},
	}, nil
}

// Name implements Channel.
func (*WebhookChannel) Name() string { return webhookChannelName }

// Send implements Channel.
func (ch *WebhookChannel) Send(ctx context.Context, note *Notification) error {
	sendCtx, cancel := context.WithTimeout(ctx, ch.timeout)
	defer cancel()

	body, err := json.Marshal(webhookPayload{
		Event:        string(note.Event),
		Severity:     string(note.Severity),
		ResourceType: note.ResourceType,
		ResourceID:   note.ResourceID,
		Summary:      note.Summary,
		Link:         note.Link,
		OccurredAt:   note.OccurredAt,
	})
	if err != nil {
		return fmt.Errorf("marshal webhook payload: %w", err)
	}

	req, err := http.NewRequestWithContext(sendCtx, http.MethodPost, ch.url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build webhook request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	if ch.token != "" {
		req.Header.Set("Authorization", "Bearer "+ch.token)
	}

	resp, err := ch.client.Do(req)
	if err != nil {
		return fmt.Errorf("send webhook to %s: %w", ch.url, err)
	}
	defer resp.Body.Close()

	_, _ = io.Copy(io.Discard, resp.Body)

	if resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf(
			"webhook %s returned status %d: %w",
			ch.url,
			resp.StatusCode,
			errChannelNonSuccess,
		)
	}

	return nil
}

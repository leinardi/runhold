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
	"strings"
	"time"

	"github.com/leinardi/runhold/internal/config"
)

const gotifyChannelName = "gotify"

// Gotify priority values (0-10 scale; see Gotify's message priority docs). warning/critical map to
// progressively higher priority so client-side "high priority" filtering (>=5, commonly used to
// bypass do-not-disturb) reflects Severity.
const (
	gotifyPriorityInfo     = 2
	gotifyPriorityWarning  = 5
	gotifyPriorityCritical = 8
)

// gotifyPayload is the JSON body POSTed to {url}/message (Gotify's message API).
type gotifyPayload struct {
	Title    string `json:"title"`
	Message  string `json:"message"`
	Priority int    `json:"priority"`
}

// GotifyChannel delivers notifications to a Gotify server (notifications.md "Notification
// Channels").
type GotifyChannel struct {
	url     string
	token   string
	timeout time.Duration
	client  *http.Client
}

// NewGotifyChannel builds a GotifyChannel from config, reading the app token from cfg.TokenFile
// when set (notifications.md "Security").
func NewGotifyChannel(
	cfg config.GotifyChannelConfig,
	timeout time.Duration,
) (*GotifyChannel, error) {
	token, err := readSecretFile(cfg.TokenFile)
	if err != nil {
		return nil, fmt.Errorf("gotify channel: %w", err)
	}

	return &GotifyChannel{
		url:     strings.TrimRight(cfg.URL, "/"),
		token:   token,
		timeout: channelTimeout(timeout),
		client:  &http.Client{},
	}, nil
}

// Name implements Channel.
func (*GotifyChannel) Name() string { return gotifyChannelName }

// Send implements Channel.
func (ch *GotifyChannel) Send(ctx context.Context, note *Notification) error {
	sendCtx, cancel := context.WithTimeout(ctx, ch.timeout)
	defer cancel()

	body, err := json.Marshal(gotifyPayload{
		Title:    fmt.Sprintf("%s: %s", note.ResourceType, note.Event),
		Message:  notificationBody(note),
		Priority: gotifyPriority(note.Severity),
	})
	if err != nil {
		return fmt.Errorf("marshal gotify payload: %w", err)
	}

	req, err := http.NewRequestWithContext(
		sendCtx, http.MethodPost, ch.url+"/message", bytes.NewReader(body),
	)
	if err != nil {
		return fmt.Errorf("build gotify request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Gotify-Key", ch.token)

	resp, err := ch.client.Do(req)
	if err != nil {
		return fmt.Errorf("send gotify message to %s: %w", ch.url, err)
	}
	defer resp.Body.Close()

	_, _ = io.Copy(io.Discard, resp.Body)

	if resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf(
			"gotify %s returned status %d: %w",
			ch.url,
			resp.StatusCode,
			errChannelNonSuccess,
		)
	}

	return nil
}

// gotifyPriority maps a Notification's Severity to a Gotify priority value.
func gotifyPriority(severity Severity) int {
	switch severity {
	case SeverityCritical:
		return gotifyPriorityCritical
	case SeverityWarning:
		return gotifyPriorityWarning
	case SeverityInfo:
		return gotifyPriorityInfo
	default:
		return gotifyPriorityInfo
	}
}

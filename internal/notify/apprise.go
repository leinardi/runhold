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

const appriseChannelName = "apprise"

// Apprise notification types (Apprise API server's `type` field), used for its own icon/coloring
// on receiving clients (e.g. Slack, Discord) that Apprise fans out to.
const (
	appriseTypeInfo    = "info"
	appriseTypeWarning = "warning"
	appriseTypeFailure = "failure"
)

// appriseTarget is the reserved routing tag applied to every notification (Apprise's `tag` field)
// so an operator's Apprise config can target a single, dedicated "runhold" URL group rather than
// every configured Apprise destination.
const appriseTarget = "runhold"

// apprisePayload is the JSON body POSTed to {url}/notify (Apprise API server's stateless
// notification endpoint).
type apprisePayload struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Type  string `json:"type"`
	Tag   string `json:"tag"`
}

// AppriseChannel delivers notifications through an Apprise API server (notifications.md
// "Notification Channels"), which itself fans out to whatever services the operator configured
// there (Slack, Discord, ntfy, …).
type AppriseChannel struct {
	url     string
	timeout time.Duration
	client  *http.Client
}

// NewAppriseChannel builds an AppriseChannel from config. Apprise has no per-channel credential of
// its own here — the Apprise server holds its downstream service credentials.
func NewAppriseChannel(cfg config.AppriseChannelConfig, timeout time.Duration) *AppriseChannel {
	return &AppriseChannel{
		url:     strings.TrimRight(cfg.URL, "/"),
		timeout: channelTimeout(timeout),
		client:  &http.Client{},
	}
}

// Name implements Channel.
func (*AppriseChannel) Name() string { return appriseChannelName }

// Send implements Channel.
func (ch *AppriseChannel) Send(ctx context.Context, note *Notification) error {
	sendCtx, cancel := context.WithTimeout(ctx, ch.timeout)
	defer cancel()

	body, err := json.Marshal(apprisePayload{
		Title: fmt.Sprintf("%s: %s", note.ResourceType, note.Event),
		Body:  notificationBody(note),
		Type:  appriseType(note.Severity),
		Tag:   appriseTarget,
	})
	if err != nil {
		return fmt.Errorf("marshal apprise payload: %w", err)
	}

	req, err := http.NewRequestWithContext(
		sendCtx, http.MethodPost, ch.url+"/notify", bytes.NewReader(body),
	)
	if err != nil {
		return fmt.Errorf("build apprise request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := ch.client.Do(req)
	if err != nil {
		return fmt.Errorf("send apprise notification to %s: %w", ch.url, err)
	}
	defer resp.Body.Close()

	_, _ = io.Copy(io.Discard, resp.Body)

	if resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf(
			"apprise %s returned status %d: %w",
			ch.url,
			resp.StatusCode,
			errChannelNonSuccess,
		)
	}

	return nil
}

// appriseType maps a Notification's Severity to an Apprise notification type.
func appriseType(severity Severity) string {
	switch severity {
	case SeverityCritical:
		return appriseTypeFailure
	case SeverityWarning:
		return appriseTypeWarning
	case SeverityInfo:
		return appriseTypeInfo
	default:
		return appriseTypeInfo
	}
}

//go:build integration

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

package integration_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// webhookPayload mirrors the JSON body internal/notify/webhook.go POSTs to a webhook channel.
type webhookPayload struct {
	Event        string    `json:"event"`
	Severity     string    `json:"severity"`
	ResourceType string    `json:"resourceType"`
	ResourceID   string    `json:"resourceId"`
	Summary      string    `json:"summary"`
	Link         string    `json:"link"`
	OccurredAt   time.Time `json:"occurredAt"`
}

// webhookSink is an httptest server that records every webhook POST it receives, safe for
// concurrent use by the notifier's background consume goroutine.
type webhookSink struct {
	srv *httptest.Server

	mu    sync.Mutex
	calls []webhookPayload
}

func newWebhookSink(t *testing.T) *webhookSink {
	t.Helper()

	sink := &webhookSink{}
	sink.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload webhookPayload

		err := json.NewDecoder(r.Body).Decode(&payload)
		if err == nil {
			sink.mu.Lock()
			sink.calls = append(sink.calls, payload)
			sink.mu.Unlock()
		}

		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(sink.srv.Close)

	return sink
}

func (sink *webhookSink) count() int {
	sink.mu.Lock()
	defer sink.mu.Unlock()

	return len(sink.calls)
}

func (sink *webhookSink) last() webhookPayload {
	sink.mu.Lock()
	defer sink.mu.Unlock()

	return sink.calls[len(sink.calls)-1]
}

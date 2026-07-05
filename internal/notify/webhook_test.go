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

package notify_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/notify"
)

func TestWebhookChannel_SendPostsJSONWithBearerToken(t *testing.T) {
	t.Parallel()

	tokenFile := filepath.Join(t.TempDir(), "token")

	err := os.WriteFile(tokenFile, []byte("s3cr3t\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	var (
		gotAuth    string
		gotBody    map[string]any
		gotContent string
	)

	server := httptest.NewServer(
		http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
			gotAuth = req.Header.Get("Authorization")
			gotContent = req.Header.Get("Content-Type")

			decodeErr := json.NewDecoder(req.Body).Decode(&gotBody)
			if decodeErr != nil {
				t.Error(decodeErr)
			}

			writer.WriteHeader(http.StatusOK)
		}),
	)
	defer server.Close()

	channel, err := notify.NewWebhookChannel(
		config.WebhookChannelConfig{URL: server.URL, TokenFile: tokenFile}, time.Second,
	)
	if err != nil {
		t.Fatalf("NewWebhookChannel: %v", err)
	}

	note := &notify.Notification{
		Event:        notify.EventDigestRefreshFailed,
		Severity:     notify.SeverityCritical,
		ResourceType: "service",
		ResourceID:   "web",
		Summary:      "digest refresh failed for web",
		Link:         "/maintenance/digest-refresh?runId=1",
		OccurredAt:   time.Now(),
	}

	err = channel.Send(context.Background(), note)
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	if gotAuth != "Bearer s3cr3t" {
		t.Errorf("Authorization header = %q, want %q", gotAuth, "Bearer s3cr3t")
	}

	if gotContent != "application/json" {
		t.Errorf("Content-Type header = %q, want application/json", gotContent)
	}

	if gotBody["event"] != string(notify.EventDigestRefreshFailed) {
		t.Errorf("body.event = %v, want %q", gotBody["event"], notify.EventDigestRefreshFailed)
	}

	if gotBody["resourceId"] != "web" {
		t.Errorf("body.resourceId = %v, want %q", gotBody["resourceId"], "web")
	}

	if gotBody["link"] != note.Link {
		t.Errorf("body.link = %v, want %q", gotBody["link"], note.Link)
	}
}

func TestWebhookChannel_SendNoTokenOmitsAuthHeader(t *testing.T) {
	t.Parallel()

	var gotAuth string

	authSeen := false

	server := httptest.NewServer(
		http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
			gotAuth, authSeen = req.Header.Get(
				"Authorization",
			), req.Header.Get(
				"Authorization",
			) != ""

			writer.WriteHeader(http.StatusOK)
		}),
	)
	defer server.Close()

	channel, err := notify.NewWebhookChannel(
		config.WebhookChannelConfig{URL: server.URL},
		time.Second,
	)
	if err != nil {
		t.Fatalf("NewWebhookChannel: %v", err)
	}

	err = channel.Send(
		context.Background(),
		&notify.Notification{Event: notify.EventPruneCompleted},
	)
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	if authSeen {
		t.Errorf("Authorization header = %q, want none", gotAuth)
	}
}

func TestWebhookChannel_SendNonSuccessStatusReturnsError(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(
		http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
			writer.WriteHeader(http.StatusInternalServerError)
		}),
	)
	defer server.Close()

	channel, err := notify.NewWebhookChannel(
		config.WebhookChannelConfig{URL: server.URL},
		time.Second,
	)
	if err != nil {
		t.Fatalf("NewWebhookChannel: %v", err)
	}

	err = channel.Send(context.Background(), &notify.Notification{Event: notify.EventPruneFailed})
	if err == nil {
		t.Fatal("Send: want error for a 500 response, got nil")
	}
}

func TestWebhookChannel_SendUnreachableURLReturnsError(t *testing.T) {
	t.Parallel()

	channel, err := notify.NewWebhookChannel(
		config.WebhookChannelConfig{URL: "http://127.0.0.1:0"}, 100*time.Millisecond,
	)
	if err != nil {
		t.Fatalf("NewWebhookChannel: %v", err)
	}

	err = channel.Send(context.Background(), &notify.Notification{Event: notify.EventPruneFailed})
	if err == nil {
		t.Fatal("Send: want error for an unreachable URL, got nil")
	}
}

func TestWebhookChannel_Name(t *testing.T) {
	t.Parallel()

	channel, err := notify.NewWebhookChannel(
		config.WebhookChannelConfig{URL: "http://example.invalid"},
		time.Second,
	)
	if err != nil {
		t.Fatalf("NewWebhookChannel: %v", err)
	}

	if channel.Name() != "webhook" {
		t.Errorf("Name() = %q, want %q", channel.Name(), "webhook")
	}
}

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

func TestGotifyChannel_SendPostsMessageWithTokenHeader(t *testing.T) {
	t.Parallel()

	tokenFile := filepath.Join(t.TempDir(), "token")

	err := os.WriteFile(tokenFile, []byte("gotify-token\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	var (
		gotToken string
		gotPath  string
		gotBody  map[string]any
	)

	server := httptest.NewServer(
		http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
			gotToken = req.Header.Get("X-Gotify-Key")
			gotPath = req.URL.Path

			decodeErr := json.NewDecoder(req.Body).Decode(&gotBody)
			if decodeErr != nil {
				t.Error(decodeErr)
			}

			writer.WriteHeader(http.StatusOK)
		}),
	)
	defer server.Close()

	channel, err := notify.NewGotifyChannel(
		config.GotifyChannelConfig{URL: server.URL + "/", TokenFile: tokenFile}, time.Second,
	)
	if err != nil {
		t.Fatalf("NewGotifyChannel: %v", err)
	}

	err = channel.Send(context.Background(), &notify.Notification{
		Event:        notify.EventAgentOffline,
		Severity:     notify.SeverityWarning,
		ResourceType: "agent",
		ResourceID:   "agent-1",
		Summary:      "agent-1 has been offline for at least 5m0s",
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	if gotToken != "gotify-token" {
		t.Errorf("X-Gotify-Key = %q, want %q", gotToken, "gotify-token")
	}

	if gotPath != "/message" {
		t.Errorf("path = %q, want /message", gotPath)
	}

	priority, ok := gotBody["priority"].(float64)
	if !ok || priority != 5 {
		t.Errorf("priority = %v, want 5 (warning)", gotBody["priority"])
	}
}

func TestGotifyChannel_SendNonSuccessStatusReturnsError(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(
		http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
			writer.WriteHeader(http.StatusUnauthorized)
		}),
	)
	defer server.Close()

	channel, err := notify.NewGotifyChannel(
		config.GotifyChannelConfig{URL: server.URL},
		time.Second,
	)
	if err != nil {
		t.Fatalf("NewGotifyChannel: %v", err)
	}

	err = channel.Send(context.Background(), &notify.Notification{Event: notify.EventPruneFailed})
	if err == nil {
		t.Fatal("Send: want error for a 401 response, got nil")
	}
}

func TestGotifyChannel_Name(t *testing.T) {
	t.Parallel()

	channel, err := notify.NewGotifyChannel(
		config.GotifyChannelConfig{URL: "http://example.invalid"},
		time.Second,
	)
	if err != nil {
		t.Fatalf("NewGotifyChannel: %v", err)
	}

	if channel.Name() != "gotify" {
		t.Errorf("Name() = %q, want %q", channel.Name(), "gotify")
	}
}

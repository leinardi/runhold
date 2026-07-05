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
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/notify"
)

func TestAppriseChannel_SendPostsNotifyWithTypeMapping(t *testing.T) {
	t.Parallel()

	var (
		gotPath string
		gotBody map[string]any
	)

	server := httptest.NewServer(
		http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
			gotPath = req.URL.Path

			err := json.NewDecoder(req.Body).Decode(&gotBody)
			if err != nil {
				t.Error(err)
			}

			writer.WriteHeader(http.StatusOK)
		}),
	)
	defer server.Close()

	channel := notify.NewAppriseChannel(
		config.AppriseChannelConfig{URL: server.URL + "/"},
		time.Second,
	)

	err := channel.Send(context.Background(), &notify.Notification{
		Event:        notify.EventDigestRefreshFailed,
		Severity:     notify.SeverityCritical,
		ResourceType: "service",
		ResourceID:   "web",
		Summary:      "digest refresh failed for web",
		Link:         "/maintenance/digest-refresh?runId=1",
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	if gotPath != "/notify" {
		t.Errorf("path = %q, want /notify", gotPath)
	}

	if gotBody["type"] != "failure" {
		t.Errorf("body.type = %v, want %q (critical -> failure)", gotBody["type"], "failure")
	}

	if gotBody["tag"] != "runhold" {
		t.Errorf("body.tag = %v, want %q", gotBody["tag"], "runhold")
	}
}

func TestAppriseChannel_SendNonSuccessStatusReturnsError(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(
		http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
			writer.WriteHeader(http.StatusBadGateway)
		}),
	)
	defer server.Close()

	channel := notify.NewAppriseChannel(config.AppriseChannelConfig{URL: server.URL}, time.Second)

	err := channel.Send(context.Background(), &notify.Notification{Event: notify.EventPruneFailed})
	if err == nil {
		t.Fatal("Send: want error for a 502 response, got nil")
	}
}

func TestAppriseChannel_Name(t *testing.T) {
	t.Parallel()

	channel := notify.NewAppriseChannel(
		config.AppriseChannelConfig{URL: "http://example.invalid"},
		time.Second,
	)

	if channel.Name() != "apprise" {
		t.Errorf("Name() = %q, want %q", channel.Name(), "apprise")
	}
}

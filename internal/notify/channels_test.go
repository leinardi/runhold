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
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/notify"
)

func TestBuildChannels_NoneEnabledReturnsEmptyMap(t *testing.T) {
	channels := notify.BuildChannels(&config.NotificationChannelsConfig{})

	assert.Empty(t, channels)
}

func TestBuildChannels_EachEnabledChannelIsKeyedByItsName(t *testing.T) {
	channels := notify.BuildChannels(&config.NotificationChannelsConfig{
		Email:   config.EmailChannelConfig{Enabled: true, SMTPHost: "smtp.example.com"},
		Webhook: config.WebhookChannelConfig{Enabled: true, URL: "https://example.local/hook"},
		Gotify:  config.GotifyChannelConfig{Enabled: true, URL: "https://gotify.example.local"},
		Apprise: config.AppriseChannelConfig{Enabled: true, URL: "https://apprise.example.local"},
	})

	assert.Len(t, channels, 4)
	assert.Contains(t, channels, "email")
	assert.Contains(t, channels, "webhook")
	assert.Contains(t, channels, "gotify")
	assert.Contains(t, channels, "apprise")
}

func TestBuildChannels_UnreadableSecretFileOmitsChannelWithoutPanicking(t *testing.T) {
	channels := notify.BuildChannels(&config.NotificationChannelsConfig{
		Webhook: config.WebhookChannelConfig{
			Enabled:   true,
			URL:       "https://example.local/hook",
			TokenFile: "/nonexistent/path/to/token",
		},
	})

	assert.NotContains(t, channels, "webhook")
}

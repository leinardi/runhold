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
	"log/slog"

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/logger"
)

// BuildChannels constructs one Channel per enabled entry in cfg, keyed by Channel.Name() so the
// result can be passed straight to NewNotifier. A channel whose construction fails (e.g. its
// `*_file` secret is unreadable) is logged and left out of the map rather than aborting startup —
// consistent with how JobsFromConfig degrades on invalid maintenance config: the controller still
// starts, and the notifier's dispatch already logs a warning for any route that names a channel
// missing from this map.
func BuildChannels(cfg *config.NotificationChannelsConfig) map[string]Channel {
	channels := make(map[string]Channel)

	if cfg.Email.Enabled {
		channel, err := NewEmailChannel(&cfg.Email, 0)
		if err != nil {
			logger.L().Error("build email notification channel", slog.String("err", err.Error()))
		} else {
			channels[channel.Name()] = channel
		}
	}

	if cfg.Webhook.Enabled {
		channel, err := NewWebhookChannel(cfg.Webhook, 0)
		if err != nil {
			logger.L().Error("build webhook notification channel", slog.String("err", err.Error()))
		} else {
			channels[channel.Name()] = channel
		}
	}

	if cfg.Gotify.Enabled {
		channel, err := NewGotifyChannel(cfg.Gotify, 0)
		if err != nil {
			logger.L().Error("build gotify notification channel", slog.String("err", err.Error()))
		} else {
			channels[channel.Name()] = channel
		}
	}

	if cfg.Apprise.Enabled {
		channel := NewAppriseChannel(cfg.Apprise, 0)
		channels[channel.Name()] = channel
	}

	return channels
}

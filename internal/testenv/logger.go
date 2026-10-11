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

package testenv

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
)

// Secret wraps a sensitive string. When passed to a redacting logger the value
// is replaced with a placeholder and never written to the log output.
type Secret string

// String returns a safe placeholder to prevent accidental logging via fmt verbs.
func (Secret) String() string { return redactedPlaceholder }

// GoString returns the placeholder for %#v as well, which would otherwise print the value.
func (Secret) GoString() string { return redactedPlaceholder }

const redactedPlaceholder = "[redacted]"

// NewLogger returns a *slog.Logger on stderr that replaces any attribute whose key is "secret" or
// whose value is of type Secret with a safe placeholder, inside groups as well.
func NewLogger() *slog.Logger {
	return newLogger(os.Stderr)
}

func newLogger(out io.Writer) *slog.Logger {
	handler := slog.NewTextHandler(out, &slog.HandlerOptions{Level: slog.LevelDebug})

	return slog.New(&redactingHandler{inner: handler})
}

type redactingHandler struct {
	inner slog.Handler
}

func (h *redactingHandler) Enabled(ctx context.Context, lvl slog.Level) bool {
	return h.inner.Enabled(ctx, lvl)
}

//nolint:gocritic // hugeParam: slog.Record is 288 B, but the signature is fixed by slog.Handler.
func (h *redactingHandler) Handle(ctx context.Context, rec slog.Record) error {
	cleaned := slog.NewRecord(rec.Time, rec.Level, rec.Message, rec.PC)
	rec.Attrs(func(attr slog.Attr) bool {
		cleaned.AddAttrs(redactAttr(attr))

		return true
	})

	err := h.inner.Handle(ctx, cleaned)
	if err != nil {
		return fmt.Errorf("inner slog handler: %w", err)
	}

	return nil
}

func (h *redactingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	redacted := make([]slog.Attr, len(attrs))
	for idx, attr := range attrs {
		redacted[idx] = redactAttr(attr)
	}

	return &redactingHandler{inner: h.inner.WithAttrs(redacted)}
}

func (h *redactingHandler) WithGroup(name string) slog.Handler {
	return &redactingHandler{inner: h.inner.WithGroup(name)}
}

func redactAttr(attr slog.Attr) slog.Attr {
	if attr.Key == "secret" {
		return slog.String("secret", redactedPlaceholder)
	}

	// A group's members are attributes of their own, and a secret one inside slog.Group would
	// otherwise reach the output untouched.
	if attr.Value.Kind() == slog.KindGroup {
		members := attr.Value.Group()
		cleaned := make([]any, len(members))

		for idx, member := range members {
			cleaned[idx] = redactAttr(member)
		}

		return slog.Group(attr.Key, cleaned...)
	}

	if _, isSecret := attr.Value.Any().(Secret); isSecret {
		return slog.String(attr.Key, redactedPlaceholder)
	}

	return attr
}

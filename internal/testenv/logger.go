//go:build integration

package testenv

import (
	"context"
	"log/slog"
	"os"
)

// Secret wraps a sensitive string. When passed to a redacting logger the value
// is replaced with a placeholder and never written to the log output.
type Secret string

// String returns a safe placeholder to prevent accidental logging via fmt verbs.
func (s Secret) String() string { return "[redacted]" }

const redactedPlaceholder = "[redacted]"

// NewLogger returns a *slog.Logger that replaces any attribute whose key is
// "secret" or whose value is of type Secret with a safe placeholder.
func NewLogger() *slog.Logger {
	handler := slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug})
	return slog.New(&redactingHandler{inner: handler})
}

type redactingHandler struct {
	inner slog.Handler
}

func (h *redactingHandler) Enabled(ctx context.Context, lvl slog.Level) bool {
	return h.inner.Enabled(ctx, lvl)
}

func (h *redactingHandler) Handle(ctx context.Context, rec slog.Record) error {
	cleaned := slog.NewRecord(rec.Time, rec.Level, rec.Message, rec.PC)
	rec.Attrs(func(attr slog.Attr) bool {
		cleaned.AddAttrs(redactAttr(attr))
		return true
	})
	return h.inner.Handle(ctx, cleaned)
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
	if _, isSecret := attr.Value.Any().(Secret); isSecret {
		return slog.String(attr.Key, redactedPlaceholder)
	}
	return attr
}

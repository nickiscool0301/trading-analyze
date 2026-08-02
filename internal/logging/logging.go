package logging

import (
	"context"
	"io"
	"log/slog"
	"net/url"
	"strings"
)

type idsKey struct{}
type IDs struct{ RunID, SourceID, IssuerID string }

func WithIDs(ctx context.Context, ids IDs) context.Context {
	return context.WithValue(ctx, idsKey{}, ids)
}
func FromContext(ctx context.Context) IDs { ids, _ := ctx.Value(idsKey{}).(IDs); return ids }
func Logger(ctx context.Context, logger *slog.Logger) *slog.Logger {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	ids := FromContext(ctx)
	attrs := make([]any, 0, 6)
	if ids.RunID != "" {
		attrs = append(attrs, "run_id", ids.RunID)
	}
	if ids.SourceID != "" {
		attrs = append(attrs, "source_id", ids.SourceID)
	}
	if ids.IssuerID != "" {
		attrs = append(attrs, "issuer_id", ids.IssuerID)
	}
	return logger.With(attrs...)
}
func SafeURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return "[invalid-url]"
	}
	parsed.User = nil
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String()
}
func SafeKey(key string) bool {
	key = strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(key, "-", "_"), " ", "_"))
	for _, token := range []string{"password", "token", "authorization", "access", "secret", "credential", "bytes", "body"} {
		if strings.Contains(key, token) {
			return true
		}
	}
	return false
}

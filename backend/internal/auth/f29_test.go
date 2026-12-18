package auth

import (
	"bytes"
	"context"
	"log/slog"
	"spjerp/internal/config"
	"strings"
	"testing"
)

func TestF29NoMailContentInLogs(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	defer slog.SetDefault(old)
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	for _, env := range []string{"development", "production"} {
		m := NewMailer(config.Config{Env: env})
		_ = m.Send(context.Background(), "PRIVATE@example.invalid", "PRIVATE subject", "https://example.invalid/reset?token=PRIVATE")
	}
	if buf.Len() == 0 || strings.Contains(buf.String(), "PRIVATE") {
		t.Fatal("log must report disabled delivery without message contents")
	}
}

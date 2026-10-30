package client

import (
	"testing"

	"github.com/splitio/go-configs-client/settings"
)

func TestValidateUserConfigStreaming(t *testing.T) {
	t.Run("valid URL keeps streaming enabled", func(t *testing.T) {
		cfg := settings.Default()
		cfg.Advanced.SyncMode = settings.SyncModeStreaming
		cfg.Advanced.StreamingURL = "https://streaming.split.io/sse"

		if err := validateUserConfig(cfg); err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if cfg.Advanced.SyncMode != settings.SyncModeStreaming {
			t.Error("expected SyncMode to remain streaming")
		}
	})

	t.Run("malformed URL disables streaming", func(t *testing.T) {
		cfg := settings.Default()
		cfg.Advanced.SyncMode = settings.SyncModeStreaming
		cfg.Advanced.StreamingURL = "not-a-url"

		if err := validateUserConfig(cfg); err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if cfg.Advanced.SyncMode != settings.SyncModePolling {
			t.Error("expected SyncMode to be disabled to polling after malformed URL")
		}
	})

	t.Run("unsupported scheme disables streaming", func(t *testing.T) {
		cfg := settings.Default()
		cfg.Advanced.SyncMode = settings.SyncModeStreaming
		cfg.Advanced.StreamingURL = "ftp://streaming.split.io/sse"

		if err := validateUserConfig(cfg); err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if cfg.Advanced.SyncMode != settings.SyncModePolling {
			t.Error("expected SyncMode to fall back to polling after unsupported scheme")
		}
	})

	t.Run("blank URL disables streaming when enabled", func(t *testing.T) {
		cfg := settings.Default()
		cfg.Advanced.SyncMode = settings.SyncModeStreaming
		cfg.Advanced.StreamingURL = ""

		if err := validateUserConfig(cfg); err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if cfg.Advanced.SyncMode != settings.SyncModePolling {
			t.Error("expected SyncMode to fall back to polling when URL is blank")
		}
	})

	t.Run("disabled streaming skips URL validation", func(t *testing.T) {
		cfg := settings.Default()
		cfg.Advanced.SyncMode = settings.SyncModePolling
		cfg.Advanced.StreamingURL = "not-a-url"

		if err := validateUserConfig(cfg); err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if cfg.Advanced.SyncMode != settings.SyncModePolling {
			t.Error("expected SyncMode to remain polling")
		}
	})
}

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

func TestValidateUserConfigSyncMode(t *testing.T) {
	const badURL = "not-a-url"
	tests := []struct {
		name string
		mode string
		url  string
		want string
	}{
		{"streaming kept", settings.SyncModeStreaming, "https://streaming.split.io", settings.SyncModeStreaming},
		{"polling kept", settings.SyncModePolling, "https://streaming.split.io", settings.SyncModePolling},
		{"singleSync kept", settings.SyncModeSingleSync, "https://streaming.split.io", settings.SyncModeSingleSync},
		{"empty becomes streaming", "", "https://streaming.split.io", settings.SyncModeStreaming},
		{"unknown becomes streaming", "push", "https://streaming.split.io", settings.SyncModeStreaming},
		{"matching is case-sensitive", "SingleSync", "https://streaming.split.io", settings.SyncModeStreaming},
		{"matching does not trim", " polling", "https://streaming.split.io", settings.SyncModeStreaming},
		// The SyncMode check runs first, so an unknown value is URL-checked as streaming.
		{"unknown with bad URL ends as polling", "push", badURL, settings.SyncModePolling},
		{"empty with bad URL ends as polling", "", badURL, settings.SyncModePolling},
		// singleSync never uses the streaming URL, so no URL can turn it into polling.
		{"singleSync with malformed URL", settings.SyncModeSingleSync, badURL, settings.SyncModeSingleSync},
		{"singleSync with unsupported scheme", settings.SyncModeSingleSync, "ftp://streaming.split.io", settings.SyncModeSingleSync},
		{"singleSync with blank URL", settings.SyncModeSingleSync, "", settings.SyncModeSingleSync},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := settings.Default()
			cfg.Advanced.SyncMode = tt.mode
			cfg.Advanced.StreamingURL = tt.url

			if err := validateUserConfig(cfg); err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if cfg.Advanced.SyncMode != tt.want {
				t.Errorf("SyncMode = %q, want %q", cfg.Advanced.SyncMode, tt.want)
			}
		})
	}
}

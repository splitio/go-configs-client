package settings

import (
	"testing"
)

func TestNormalizeSDKConfStreamingEnabledCustomURL(t *testing.T) {
	config, errs := NormalizeSDKConf(AdvancedConfig{
		SyncMode:     SyncModeStreaming,
		StreamingURL: "https://custom.streaming.example.com",
	})
	if len(errs) != 0 {
		t.Errorf("expected no errors, got %v", errs)
	}
	if !config.StreamingEnabled {
		t.Error("expected StreamingEnabled to be true")
	}
	if config.StreamingServiceURL != "https://custom.streaming.example.com/sse" {
		t.Errorf("expected custom StreamingServiceURL, got %s", config.StreamingServiceURL)
	}
}

func TestNormalizeSDKConfStreamingEnabledBlankURL(t *testing.T) {
	config, _ := NormalizeSDKConf(AdvancedConfig{
		SyncMode:     SyncModeStreaming,
		StreamingURL: "",
	})
	if !config.StreamingEnabled {
		t.Error("expected StreamingEnabled to be true")
	}
	if config.StreamingServiceURL == "" {
		t.Error("expected StreamingServiceURL to fall back to commons default, got empty string")
	}
}

func TestNormalizeSDKConfStreamingDisabled(t *testing.T) {
	config, _ := NormalizeSDKConf(AdvancedConfig{
		SyncMode:     SyncModePolling,
		StreamingURL: "https://custom.streaming.example.com/sse",
	})
	if config.StreamingEnabled {
		t.Error("expected StreamingEnabled to be false")
	}
}

func TestNormalizeSDKConfStreamingAppendsSSEPath(t *testing.T) {
	for _, base := range []string{"https://custom.streaming.example.com", "https://custom.streaming.example.com/"} {
		config, _ := NormalizeSDKConf(AdvancedConfig{
			SyncMode:     SyncModeStreaming,
			StreamingURL: base,
		})
		if config.StreamingServiceURL != "https://custom.streaming.example.com/sse" {
			t.Errorf("base %q: expected /sse appended, got %s", base, config.StreamingServiceURL)
		}
	}
}
